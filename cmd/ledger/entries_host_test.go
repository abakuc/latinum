package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abakuc/katra"
)

var denied = fmt.Errorf("denied")

type entryHost struct {
	server
	mu     sync.Mutex
	db     store
	engine engine
}

// Every request field is a string except ledger. No client-supplied scope,
// duplicate keys, nulls, field aliases or additional JSON values.
func parse(r io.Reader) (entry, bool) {
	raw, err := io.ReadAll(io.LimitReader(r, 2049))
	if err != nil || len(raw) > 2048 {
		return entry{}, false
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return entry{}, false
	}
	var e entry
	fields := map[string]*string{"secondDebit": &e.SecondDebit, "secondCredit": &e.SecondCredit, "secondAmount": &e.SecondAmount, "kind": &e.Kind, "requestId": &e.Request, "asset": &e.Asset, "account": &e.Account, "normal": &e.Normal, "debit": &e.Debit, "credit": &e.Credit, "amount": &e.Amount, "pendingId": &e.Pending}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return entry{}, false
		}
		if k == "ledger" && e.Ledger == 0 {
			if d.Decode(&e.Ledger) != nil || e.Ledger == 0 {
				return entry{}, false
			}
			continue
		}
		p := fields[k.(string)]
		if p == nil || *p != "" || d.Decode(p) != nil || *p == "" {
			return entry{}, false
		}
	}
	_, err = d.Token()
	return e, err == nil && d.Decode(new(any)) == io.EOF
}
func (s *entryHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	auth := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(auth, "Bearer ")
	g, exists := s.grant(r, token, ok)
	if !ok || !exists || len(r.Header.Values("Authorization")) != 1 {
		respond(w, 403, "denied")
		return
	}
	j := journal{g.Tenant, s.db}
	ctx := r.Context()
	if r.Method == "POST" {
		e, ok := parse(r.Body)
		if !ok || r.URL.RawQuery != "" {
			respond(w, 400, "invalid")
			return
		}
		allowed := false
		switch r.URL.Path {
		case "/ledgers":
			allowed = g.Register && e.Kind == "ledger"
		case "/accounts":
			allowed = g.Register && e.Kind == "account"
		case "/transfers":
			allowed = g.Transfer && (e.Kind == "linked" || e.Kind == "transfer" || e.Kind == "reserve" || e.Kind == "post" || e.Kind == "partial" || e.Kind == "void")
		}
		if g.Scope != nil {
			allowed = allowed && e.Ledger == g.Scope.Ledger
			if e.Kind == "ledger" {
				allowed = allowed && e.Asset == g.Scope.Asset
			} else if allowed {
				rows, err := j.load(ctx)
				if err != nil && (len(rows) == 0 || rows[len(rows)-1].entry != e) {
					fail(w, err)
					return
				}
				allowed = false
				for _, row := range rows {
					if row.Kind == "ledger" && row.Ledger == e.Ledger && row.Asset == g.Scope.Asset {
						allowed = true
					}
				}
			}
		}
		if !allowed {
			respond(w, 403, "denied")
			return
		}
		if s.access != nil {
			if err := s.access.permit(ctx, j, token, e); err != nil {
				if err == denied {
					respond(w, 403, "denied")
				} else {
					fail(w, err)
				}
				return
			}
		}
		if err := j.apply(ctx, s.engine, e); err != nil {
			fail(w, err)
			return
		}
		// A partial capture can be committed even when its reply is lost.
		// Report success only after a stable read of both sides, including
		// on exact retry. Never invite a replacement instruction.
		if e.Kind == "partial" {
			rows, err := j.load(ctx)
			if err == nil {
				_, err = j.inspect(ctx, s.engine, e.Ledger, rows)
			}
			if err != nil {
				fail(w, unknown)
				return
			}
		}
		respond(w, 200, e)
		return
	}
	if r.Method != "GET" {
		respond(w, 405, "method")
		return
	}
	if c, ok := j.db.(*prefixStore); ok && r.URL.Path == "/reconciliation" {
		c.clear()
	}
	rows, err := j.load(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	type definition struct {
		ID    uint32 `json:"ledger"`
		Asset string `json:"asset"`
		Scale int    `json:"scale"`
	}
	ledgers := []definition{}
	var selected definition
	for _, v := range rows {
		if v.Kind == "ledger" {
			if g.Scope != nil && (v.Ledger != g.Scope.Ledger || v.Asset != g.Scope.Asset) {
				continue
			}
			l := definition{v.Ledger, v.Asset, 7}
			ledgers = append(ledgers, l)
			if (r.URL.Path == "/statements" || r.URL.Path == "/refusals") && r.URL.Query().Get("ledger") == strconv.FormatUint(uint64(l.ID), 10) {
				statement(w, r, rows, l.ID)
				return
			}
			if r.URL.RawQuery == "ledger="+strconv.FormatUint(uint64(l.ID), 10) {
				selected = l
			}
		}
	}
	if r.URL.Path == "/ledgers" && r.URL.RawQuery == "" {
		respond(w, 200, ledgers)
		return
	}
	if selected.ID == 0 || (r.URL.Path != "/accounts" && r.URL.Path != "/reconciliation") {
		respond(w, 404, "absent")
		return
	}
	result, err := j.inspect(ctx, s.engine, selected.ID, rows)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, map[string]any{"status": "matched", "definition": selected, "accounts": result})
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

// Only positive, immutable provider reads can be reused under the writer lock.
// Missing records, errors and incomplete admissions always go to the provider.
type prefixStore struct {
	store
	mu    sync.Mutex
	cache map[string]string
}

func (s *prefixStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache = map[string]string{}
}
func (s *prefixStore) remembered(k string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache[k]
}
func (s *prefixStore) call(ctx context.Context, path string, args ...string) (string, error) {
	if path == "lookup" {
		if v := s.remembered(args[0]); v != "" {
			return v, nil
		}
	}
	v, err := s.store.call(ctx, path, args...)
	if err == nil && path == "lookup" && v != "" {
		s.mu.Lock()
		s.cache[args[0]] = v
		s.mu.Unlock()
	}
	return v, err
}

// refusedEntry adds the engine's codes to an instruction without effect.
type refusedEntry struct {
	entry
	Codes []string `json:"codes"`
}

// statement lists instructions with an effect at /statements and definite
// refusals at /refusals. Both only ever grow at the end.
func statement(w http.ResponseWriter, r *http.Request, rows []record, id uint32) {
	if r.URL.ForceQuery || r.URL.RawPath != "" {
		respond(w, 400, "invalid")
		return
	}
	q := r.URL.Query()
	start, e1 := strconv.Atoi(q.Get("offset"))
	end, e2 := strconv.Atoi(q.Get("end"))
	all := []any{}
	for _, row := range rows {
		if row.Ledger != id || (row.codes != "") != (r.URL.Path == "/refusals") {
			continue
		}
		if row.codes != "" {
			all = append(all, refusedEntry{row.entry, strings.Split(row.codes, ",")})
		} else {
			all = append(all, row.entry)
		}
	}
	if e1 != nil || e2 != nil || start < 0 || start > end || end > len(all) || r.URL.RawQuery != fmt.Sprintf("ledger=%d&offset=%d&end=%d", id, start, end) {
		respond(w, 400, "invalid")
		return
	}
	if end == 0 {
		end = len(all)
	}
	next := min(start+64, end)
	respond(w, 200, map[string]any{"next": next, "end": end, "entries": all[start:next]})
}
