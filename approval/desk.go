// Package approval orchestrates the bounded, synthetic two-tenant approval desk.
// Identity, trusted time, storage and presentation belong to the host.
package approval

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/abakuc/latinum/internal/asset"
	"github.com/abakuc/latinum/internal/book"
)

var ErrRefused = errors.New("refused")

type Actor struct {
	Scope      string
	Person     string
	Generation int64
}
type Command struct {
	TemplateRevision *int          `json:"templateRevision,omitempty"`
	AlwaysDual       bool          `json:"alwaysDual,omitempty"`
	Request          *book.Request `json:"request,omitempty"`
	PreviewDigest    string        `json:"previewDigest,omitempty"`
	Action           string
	ID               string
	Draft            string
	Provider         string
	Makers           string
	Reviewers        string
	Payee            string
	Amount           string
	Seal             string
}
type Evidence struct {
	Anchor   string
	Draft    string
	Provider string
	People   []string
	Refusal  *Refusal `json:",omitempty"`
}

// Refusal carries the host facts a close action needs (specs/refusal). Only the
// sender host, which owns the journal and the ledger client, may establish them.
//   - Journal: every hold and post batch of the release is journalled refused
//     or has never been journalled.
//   - Definite: at least one batch was refused by an exact create response.
//   - Absent: an authoritative lookup of every hold and post ID found nothing.
type Refusal struct {
	ID       string
	Seal     string
	Journal  bool
	Definite bool
	Absent   bool
	Codes    []string
}

// Closure is the attributed record of a closed refusal. Nothing is deleted:
// the item, its charge, votes, seal and outbox entry are kept.
type Closure struct {
	ID     string   `json:"id"`
	Person string   `json:"person"`
	At     int64    `json:"at"`
	Codes  []string `json:"codes"`
}
type Config struct {
	AlwaysDual bool   `json:"alwaysDual,omitempty"`
	Provider   string `json:"provider"`
	Makers     string `json:"makers"`
	Reviewers  string `json:"reviewers"`
	Anchor     string `json:"anchor,omitempty"`
}
type Connection struct {
	Config
	By     string `json:"by"`
	ID     string `json:"id"`
	Tested bool   `json:"tested"`
	Until  int64  `json:"until,omitempty"`
}
type Item struct {
	Plan       *book.Plan `json:"plan,omitempty"`
	ID         string     `json:"id"`
	Maker      string     `json:"maker"`
	Payee      string     `json:"payee"`
	Amount     int32      `json:"amount"`
	Generation int64      `json:"generation"`
	Created    int64      `json:"created"`
	Expires    int64      `json:"expires"`
	Required   int32      `json:"required"`
	Votes      []string   `json:"votes"`
	Status     string     `json:"status"`
	Seal       string     `json:"seal"`
}
type Notice struct {
	ID   string `json:"id"`
	To   string `json:"to"`
	Read bool   `json:"read"`
}
type Charge struct {
	ID     string `json:"id"`
	Amount int32  `json:"amount"`
	At     int64  `json:"at"`
}
type Intent struct {
	ID   string `json:"id"`
	Seal string `json:"seal"`
}
type Event struct {
	Action string  `json:"action"`
	Person string  `json:"person"`
	ID     *string `json:"id"`
}
type State struct {
	TemplateRevisions map[string]int `json:"templateRevisions,omitempty"`
	Scope             string         `json:"scope"`
	Generation        int64          `json:"generation"`
	Clock             int64          `json:"clock"`
	Limit             int32          `json:"limit"`
	Enabled           bool           `json:"enabled"`
	Revision          int64          `json:"revision"`
	Active            *Connection    `json:"active"`
	Draft             *Connection    `json:"draft"`
	Items             []Item         `json:"items"`
	Notices           []Notice       `json:"notices"`
	Charges           []Charge       `json:"charges"`
	Outbox            []Intent       `json:"outbox"`
	Closures          []Closure      `json:"closures,omitempty"`
	Event             *Event         `json:"event,omitempty"`
}

func validScope(scope string) bool { return asset.For(scope).ID != 0 }
func Initial(scope string) (State, error) {
	if !validScope(scope) {
		return State{}, ErrRefused
	}
	return State{Scope: scope, Limit: asset.Limit(scope), Items: []Item{}, Notices: []Notice{}, Charges: []Charge{}, Outbox: []Intent{}}, nil
}
func (s State) current(d Directory, a Actor, now int64) bool {
	return validScope(s.Scope) && s.Scope == a.Scope && s.Generation == a.Generation && s.Generation >= 0 &&
		d.role(s.Scope, a.Person) != "" && s.Clock >= 0 && now >= s.Clock && now <= 9007199254740991-900000 &&
		s.Limit == asset.Limit(s.Scope) && s.Enabled == (s.Active != nil) && (!s.Enabled || s.Active.valid() && s.Active.Tested)
}
func (e *Engine) View(ctx context.Context, s State, a Actor, now int64) (map[string]any, error) {
	if !s.current(e.directory, a, now) {
		return nil, ErrRefused
	}
	spent := e.spent(ctx, s, now)
	if spent < 0 {
		return nil, ErrRefused
	}
	var draft *Connection
	isAdmin := e.directory.role(s.Scope, a.Person) == "admin"
	if isAdmin {
		draft = s.Draft
	}
	items := []Item{}
	for _, x := range s.Items {
		if !isAdmin && e.directory.role(s.Scope, a.Person) != "reviewer" && x.Maker != a.Person {
			continue
		}
		if x.Status == "open" && now >= x.Expires {
			x.Status = "expired"
		}
		items = append(items, x)
	}
	notices := []Notice{}
	for _, n := range s.Notices {
		if n.To == a.Person {
			notices = append(notices, n)
		}
	}
	return map[string]any{"scope": s.Scope, "person": a.Person, "generation": s.Generation, "enabled": s.Enabled, "active": s.Active, "admin": isAdmin, "draft": draft, "spent": spent, "limit": s.Limit, "items": items, "notices": notices}, nil
}

var group = regexp.MustCompile("^[a-zA-Z0-9._:@-]{1,80}$")
var identifier = regexp.MustCompile("^[a-z0-9-]{1,32}$")
var payee = regexp.MustCompile("^[A-Za-z0-9 -]{1,48}$")
var amount = regexp.MustCompile("^[1-9][0-9]{0,9}$")

func (c Config) valid() bool {
	switch c.Provider {
	case "passkey":
		return c.Makers == "operations" && c.Reviewers == "treasury" && c.Anchor == ""
	case "work":
		return c.Anchor != "" && c.Makers != c.Reviewers && group.MatchString(c.Makers) && group.MatchString(c.Reviewers)
	}
	return false
}
func digest(values ...any) string {
	data, err := json.Marshal(values)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func (x Item) seal(scope string) string {
	if x.Plan != nil {
		return digest(scope, x.Generation, x.ID, x.Maker, x.Payee, x.Amount, x.Created, x.Expires, x.Required, x.Plan)
	}
	return digest(scope, x.Generation, x.ID, x.Maker, x.Payee, x.Amount, x.Created, x.Expires, x.Required)
}

func (s *State) configure(directory Directory, p string, c Command, now int64, proof Evidence) bool {
	if directory.role(s.Scope, p) != "admin" {
		return false
	}
	d := s.Draft
	switch c.Action {
	case "draft":
		cfg := Config{AlwaysDual: c.AlwaysDual, Provider: c.Provider, Makers: c.Makers, Reviewers: c.Reviewers}
		if cfg.Provider == "work" {
			cfg.Anchor = proof.Anchor
		}
		if !cfg.valid() {
			return false
		}
		s.Draft = &Connection{Config: cfg, By: p, ID: digest(s.Scope, s.Revision, p, cfg)}
		return true
	case "disable":
		if !s.Enabled {
			return false
		}
		s.Enabled = false
		s.Active = nil
	case "activate", "test":
		if d == nil || d.ID != c.Draft || !d.valid() || d.Provider == "work" && proof.Anchor != d.Anchor {
			return false
		}
		if c.Action == "test" {
			if d.By != p || proof.Draft != d.ID || proof.Provider != d.Provider || !slices.Equal(proof.People, directory.operators(s.Scope)) {
				return false
			}
			updated := *d
			updated.Tested = true
			updated.Until = now + 300000
			s.Draft = &updated
			return true
		}
		if directory.role(s.Scope, d.By) != "admin" || d.By == p || !d.Tested || now >= d.Until {
			return false
		}
		s.Active = d
		s.Enabled = true
	default:
		return false
	}
	s.Draft = nil
	s.Generation++
	for i, x := range s.Items {
		if x.Status == "open" {
			s.Items[i].Status = "superseded"
		}
	}
	return true
}

// Transition computes a proposed snapshot for a trusted host. The host must
// verify a fresh assertion over this exact command and commit conditionally.
// Never accept a snapshot, actor, evidence or clock from a browser.
func (e *Engine) Transition(ctx context.Context, before State, a Actor, c Command, now int64, proof Evidence) (State, error) {
	if !before.current(e.directory, a, now) || !e.knows(before) || (c.TemplateRevision != nil && (c.Request == nil || c.Action != "submit")) {
		return State{}, ErrRefused
	}
	s := before
	s.Items = slices.Clone(s.Items)
	s.Notices = slices.Clone(s.Notices)
	s.Charges = slices.Clone(s.Charges)
	s.Outbox = slices.Clone(s.Outbox)
	s.Closures = slices.Clone(s.Closures)
	s.Clock = now
	s.Revision++
	s.Event = &Event{Action: c.Action, Person: a.Person}
	if c.ID != "" {
		s.Event.ID = &c.ID
	}
	switch c.Action {
	case "draft", "disable", "test", "activate":
		if !s.configure(e.directory, a.Person, c, now, proof) {
			return State{}, ErrRefused
		}
		return s, nil
	}
	if !s.Enabled {
		return State{}, ErrRefused
	}
	if c.Action == "read" {
		for i, n := range s.Notices {
			if n.To == a.Person && n.ID == c.ID {
				s.Notices[i].Read = true
				return s, nil
			}
		}
		return State{}, ErrRefused
	}
	var item *Item
	for i := range s.Items {
		if s.Items[i].ID == c.ID {
			item = &s.Items[i]
			break
		}
	}
	if c.Action == "close" {
		if item == nil || !e.closable(ctx, before, *item, a.Person, c, proof) {
			return State{}, ErrRefused
		}
		item.Status = "refused"
		s.Closures = append(s.Closures, Closure{ID: item.ID, Person: a.Person, At: now, Codes: slices.Clone(proof.Refusal.Codes)})
		return s, nil
	}
	if c.Action == "submit" {
		var plan *book.Plan
		if c.Request != nil {
			if c.Amount != "" || c.Payee != "" {
				return State{}, ErrRefused
			}
			if item != nil {
				if item.Plan == nil || (c.TemplateRevision != nil && *c.TemplateRevision != item.Plan.Revision) || a.Person != item.Maker || item.Generation != s.Generation || !e.permit(s.Scope, a.Person, "propose", *item) || c.PreviewDigest != digest("plan", s.Scope, s.Generation, c.ID, a.Person, *item.Plan, item.Required) {
					return State{}, ErrRefused
				}
				r := originalInstruction(*item.Plan)
				if book.Hash(r) != book.Hash(*c.Request) {
					return State{}, ErrRefused
				}
				return before, nil
			}
			preview, err := e.Preview(ctx, before, a, c, now)
			if err != nil || preview.Digest != c.PreviewDigest || !e.templateStep(ctx, 17, 1, 3, 39) {
				return State{}, ErrRefused
			}
			plan = &preview.Plan
			c.Payee = plan.Template
			c.Amount = plan.Amount
		} else if c.PreviewDigest != "" || item != nil && item.Plan != nil {
			return State{}, ErrRefused
		}

		if !identifier.MatchString(c.ID) || !payee.MatchString(c.Payee) || strings.TrimSpace(c.Payee) != c.Payee || !amount.MatchString(c.Amount) {
			return State{}, ErrRefused
		}
		n, err := strconv.ParseInt(c.Amount, 10, 32)
		if err != nil {
			return State{}, ErrRefused
		}
		if item != nil {
			if !e.permit(s.Scope, a.Person, "propose", *item) || item.Amount != int32(n) || item.Payee != c.Payee || item.Generation != s.Generation {
				return State{}, ErrRefused
			}
			return before, nil
		}
		required := e.required(ctx, s, now, n)
		if required != 1 && required != 2 {
			return State{}, ErrRefused
		}
		x := Item{Plan: plan, ID: c.ID, Maker: a.Person, Payee: c.Payee, Amount: int32(n), Generation: s.Generation, Created: now, Expires: now + 900000, Required: required, Votes: []string{}, Status: "open"}
		x.Seal = x.seal(s.Scope)
		if !e.permit(s.Scope, a.Person, "propose", x) {
			return State{}, ErrRefused
		}
		s.Items = append(s.Items, x)
		for _, member := range e.directory.members(s.Scope) {
			if member.Role != "reviewer" {
				continue
			}
			to := member.ID
			s.Notices = append(s.Notices, Notice{ID: x.ID, To: to})
		}
		return s, nil
	}
	if item == nil || item.Status != "open" || now >= item.Expires || item.Generation != s.Generation || item.Seal != c.Seal || item.seal(s.Scope) != c.Seal || !e.permit(s.Scope, a.Person, c.Action, *item) {
		return State{}, ErrRefused
	}
	switch c.Action {
	case "reject":
		// A reviewer who has already voted cannot then reject on their own, as in
		// conformance/authority/fixture.mjs: one decision per person.
		if slices.Contains(item.Votes, a.Person) {
			return State{}, ErrRefused
		}
		item.Status = "rejected"
	case "cancel":
		item.Status = "cancelled"
	case "approve":
		if s.Active.AlwaysDual && item.Required != 2 {
			return State{}, ErrRefused
		}
		if !e.permit(s.Scope, item.Maker, "propose", *item) {
			return State{}, ErrRefused
		}
		if item.Plan != nil {
			prior, err := e.committed(ctx, s)
			if err != nil || item.Plan.Revision != s.revision(item.Plan.Template) || e.validatePlan(s.Scope, *item, prior) != nil {
				return State{}, ErrRefused
			}
		}
		item.Votes = append(slices.Clone(item.Votes), a.Person)
		for i, p := range item.Votes {
			if slices.Contains(item.Votes[:i], p) || !e.permit(s.Scope, p, "approve", *item) {
				return State{}, ErrRefused
			}
		}
		switch e.decision(ctx, s.Scope, "quorum", uint64(e.spent(ctx, s, now)), uint64(item.Amount), uint64(item.Required), uint64(len(item.Votes))) {
		case 0:
		case 1:
			if item.Plan != nil && !e.templateStep(ctx, 39, 2, 3, 55) {
				return State{}, ErrRefused
			}
			item.Status = "released"
			s.Charges = append(s.Charges, Charge{item.ID, item.Amount, now})
			s.Outbox = append(s.Outbox, Intent{item.ID, item.Seal})
		default:
			return State{}, ErrRefused
		}
	default:
		return State{}, ErrRefused
	}
	return s, nil
}
