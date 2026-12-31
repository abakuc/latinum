package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/abakuc/katra"
	cedar "github.com/cedar-policy/cedar-go"
)

var denied = fmt.Errorf("denied")

const issuer = "http://127.0.0.1:5556"
const admission = `
permit(principal == Role::"operations",action in [Action::"read",Action::"submit"],resource)
 when {context.tenant == resource.id};
permit(principal == Role::"review",action == Action::"approve",resource)
 when {context.tenant == resource.id};
`

type session struct {
	Subject, Issuer, Audience, Tenant, Role, ID string
	Generation, Issued, Expires                 uint64
	Active                                      bool
}
type approvalProof struct {
	Reviewer, ID, Operation, Revision string
	At                                uint64
}
type directory struct {
	Revoked         map[string]bool
	Generation      uint64
	Revision, Limit string
	Dual            *bool
	Sessions        map[string]session
	Reviews         map[string]approvalProof
}
type authority struct {
	dir, profile string
	engine       *katra.Engine
}

func digest(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }
func (a *authority) read() (directory, bool) {
	var d directory
	b, e := os.ReadFile(filepath.Join(a.dir, "policy.json"))
	if e != nil || json.Unmarshal(b, &d) != nil || !name.MatchString(d.Revision) || d.Dual == nil || d.Generation == 0 || !integer.MatchString(d.Limit) {
		return directory{}, false
	}
	if a.profile != "" {
		sessions, err := os.ReadFile(filepath.Join(a.dir, "sessions.json"))
		var issued map[string]session
		if err != nil || json.Unmarshal(sessions, &issued) != nil || len(issued) == 0 {
			return directory{}, false
		}
		if d.Sessions == nil {
			d.Sessions = map[string]session{}
		}
		for k, v := range issued {
			d.Sessions[k] = v
		}
	}
	for k, v := range d.Sessions {
		if d.Revoked[v.Subject] || d.Revoked[v.ID] {
			v.Active = false
			d.Sessions[k] = v
		}
	}
	return d, true
}
func facts(d directory, s session, act, op string, now uint64) katra.Facts {
	b := katra.Binding{Issuer: issuer, Audience: "latinum", Subject: s.Subject, Kind: "workload", Tenant: s.Tenant}
	if s.Role == "review" {
		b.Kind = "human"
	}
	asserted := b
	asserted.Issuer = s.Issuer
	asserted.Audience = s.Audience
	return katra.Facts{Expected: b, Assertion: katra.Assertion{Binding: asserted, Session: s.ID, Generation: s.Generation, Verified: true, Issued: s.Issued, Expires: s.Expires},
		State: katra.State{Binding: b, Active: s.Active, Generation: d.Generation}, Now: now, MaxAge: 60000,
		Request: katra.Request{Tenant: b.Tenant, Audience: b.Audience, Action: act, Operation: op, ResourceType: "tenant", ResourceID: b.Tenant, Revision: d.Revision}}
}
func rolePolicy(role string) katra.Policy {
	return func(_ context.Context, b katra.Binding, r katra.Request) (katra.Decision, error) {
		ps, err := cedar.NewPolicySetFromBytes("consumer.cedar", []byte(admission))
		if err != nil {
			return "", err
		}
		id := func(k, v string) cedar.EntityUID { return cedar.NewEntityUID(cedar.EntityType(k), cedar.String(v)) }
		target := id("Tenant", r.ResourceID)
		entities := cedar.EntityMap{target: {UID: target, Attributes: cedar.NewRecord(cedar.RecordMap{"id": cedar.String(r.ResourceID)})}}
		decision, diag := cedar.Authorize(ps, entities, cedar.Request{Principal: id("Role", role), Action: id("Action", r.Action), Resource: target, Context: cedar.NewRecord(cedar.RecordMap{"tenant": cedar.String(b.Tenant)})})
		if decision != cedar.Allow || len(diag.Errors) > 0 {
			return "", nil
		}
		if r.Action == "approve" {
			return katra.StepUp, nil
		}
		return katra.Allow, nil
	}
}
func (a *authority) check(r *http.Request, token string) (grant, bool) {
	d, ok := a.read()
	if !ok || len(token) < 32 {
		return grant{}, false
	}
	s := d.Sessions[digest(token)]
	action := "read"
	if r.Method == "POST" {
		action = "submit"
	}
	f := facts(d, s, action, digest(r.URL.RequestURI()), uint64(time.Now().UnixMilli()))
	return grant{Tenant: s.Tenant, Register: true, Transfer: true}, name.MatchString(s.Tenant) && a.engine.Authorize(r.Context(), f, rolePolicy(s.Role), nil) == nil
}

func exposure(e entry) *big.Int {
	sum := new(big.Int)
	switch e.Kind {
	case "transfer", "reserve", "linked":
		sum.SetString(e.Amount, 10)
		if e.Kind == "linked" {
			v, _ := new(big.Int).SetString(e.SecondAmount, 10)
			sum.Add(sum, v)
		}
	}
	return sum
}

// The writer lock serialises limit admission with the journal claim.
// TigerBeetle timestamps are in nanoseconds. Resolution spends no new limit.
func within(rows []record, e entry, now time.Time, limit string) bool {
	max, ok := new(big.Int).SetString(limit, 10)
	if !ok {
		return false
	}
	total := exposure(e)
	for _, r := range rows {
		// A refused instruction has no stamp, so it never counts.
		if r.Ledger != e.Ledger || r.stamp < uint64(now.Add(-time.Hour).UnixNano()) {
			continue
		}
		total.Add(total, exposure(r.entry))
	}
	return total.Cmp(max) <= 0
}
func (a *authority) permit(ctx context.Context, j journal, token string, e entry) error {
	rows, err := j.load(ctx)
	lap("permitLoad")
	lapStore("permitLoad")
	replay := false
	for _, r := range rows {
		if r.Request == e.Request {
			if r.entry != e {
				return conflict
			}
			replay = true
		}
	}
	if err != nil && !replay {
		return unknown
	}
	if !replay && (!valid(rows, e) || !usable(rows, e) || len(rows) >= capacity) {
		return conflict
	}
	d, ok := a.read()
	if !ok {
		return denied
	}
	now := time.Now()
	s := d.Sessions[digest(token)]
	op := digest(j.tenant + "/" + e.text())
	if s.Tenant != j.tenant || a.engine.Authorize(ctx, facts(d, s, "submit", op, uint64(now.UnixMilli())), rolePolicy(s.Role), nil) != nil {
		return denied
	}
	if !replay && !within(rows, e, now, d.Limit) {
		return denied
	}
	if !*d.Dual || exposure(e).Sign() == 0 {
		return nil
	}
	p, ok := d.Reviews[op]
	reviewer := d.Sessions[p.Reviewer]
	if !ok || reviewer.Tenant != s.Tenant || reviewer.Subject == s.Subject || p.Revision != d.Revision || p.Operation != op {
		return denied
	}
	f := facts(d, reviewer, "approve", op, uint64(now.UnixMilli()))
	f.Proof = &katra.Proof{Binding: f.Expected, Session: reviewer.ID, Generation: reviewer.Generation, Request: f.Request, ID: p.ID, Verified: true, At: p.At}
	if a.engine.Authorize(ctx, f, rolePolicy(reviewer.Role), func(ctx context.Context, id string) (bool, error) {
		value, err := j.db.call(ctx, "commit", key("done", "review", id), op)
		return value == "created" || value == "duplicate" && replay, err
	}) != nil {
		return denied
	}
	return nil
}
