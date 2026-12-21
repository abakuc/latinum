// Package migration compares bounded synthetic snapshots. It has no importer,
// financial writer, package loader or authority to attest a comparison.
package migration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"unicode/utf8"
)

type Account struct{ ID, Asset string }
type Event struct {
	Sequence                                          int
	ID, Kind, Debit, Credit, Asset, Amount, PendingID string
	Linked                                            bool
}
type Snapshot struct {
	Tenant   string
	Scale    int
	Count    int
	Accounts []Account
	Events   []Event
}
type Financial struct {
	Version string
	// Source reference to destination ID. Original references stay in the packet.
	Accounts map[string]string
}
type Edge struct{ From, To string }
type Business struct {
	Version string
	Labels  map[string]string
	// Account reference to customer entity ID.
	Bindings map[string]string
	Edges    []Edge
}
type Pins struct{ Source, Financial, Business string }

func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}
func Pin(s Snapshot, f Financial, b *Business) Pins {
	pins := Pins{digest(s), digest(f), "omitted"}
	if b != nil {
		pins.Business = digest(b)
	}
	return pins
}

type Totals struct{ DebitsPosted, CreditsPosted, DebitsPending, CreditsPending string }
type Position struct {
	Source, ID, Asset string
	Totals            Totals
}
type Projection struct {
	Tenant    string
	Positions []Position
	Events    []Event
}
type Report struct {
	Pins       Pins
	Financial  string
	Business   string
	Projection Projection
	Unmapped   []string
}

var blocked = errors.New("quarantined financial history")
var identifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9:/._-]{0,127}$")
var amount = regexp.MustCompile("^[1-9][0-9]{0,38}$")

type sums struct{ dp, cp, dr, cr big.Int }

func project(ctx context.Context, s Snapshot, f Financial) (Projection, error) {
	if !identifier.MatchString(s.Tenant) || s.Scale != 7 || s.Count != len(s.Events) || len(s.Accounts) != len(f.Accounts) || !identifier.MatchString(f.Version) {
		return Projection{}, blocked
	}
	out := Projection{Tenant: s.Tenant}
	totals := map[string]*sums{}
	assets := map[string]string{}
	for _, a := range s.Accounts {
		id := f.Accounts[a.ID]
		if !identifier.MatchString(a.ID) || !identifier.MatchString(a.Asset) || !identifier.MatchString(id) || totals[id] != nil {
			return Projection{}, blocked
		}
		totals[id] = new(sums)
		assets[id] = a.Asset
	}
	seen := map[string]bool{}
	pending := map[string]Event{}
	for i, e := range s.Events {
		if err := ctx.Err(); err != nil {
			return Projection{}, err
		}
		if e.Sequence != i+1 || seen[e.ID] || !identifier.MatchString(e.ID) || !amount.MatchString(e.Amount) || (e.Linked && i+1 == len(s.Events)) {
			return Projection{}, blocked
		}
		seen[e.ID] = true
		e.Debit = f.Accounts[e.Debit]
		e.Credit = f.Accounts[e.Credit]
		d, c := totals[e.Debit], totals[e.Credit]
		if d == nil || c == nil || d == c || assets[e.Debit] != e.Asset || assets[e.Credit] != e.Asset {
			return Projection{}, blocked
		}
		v, _ := new(big.Int).SetString(e.Amount, 10)
		if v.BitLen() > 128 {
			return Projection{}, blocked
		}
		switch e.Kind {
		case "transfer", "reserve":
			if e.PendingID != "" {
				return Projection{}, blocked
			}
			if e.Kind == "reserve" {
				pending[e.ID] = e
				d.dr.Add(&d.dr, v)
				c.cr.Add(&c.cr, v)
			}
		case "post", "void":
			p, ok := pending[e.PendingID]
			if !ok || p.Debit != e.Debit || p.Credit != e.Credit || p.Amount != e.Amount || p.Asset != e.Asset {
				return Projection{}, blocked
			}
			delete(pending, e.PendingID)
			d.dr.Sub(&d.dr, v)
			c.cr.Sub(&c.cr, v)
		default:
			return Projection{}, blocked
		}
		if e.Kind == "transfer" || e.Kind == "post" {
			d.dp.Add(&d.dp, v)
			c.cp.Add(&c.cp, v)
		}
		if new(big.Int).Add(&d.dp, &d.dr).BitLen() > 128 || new(big.Int).Add(&c.cp, &c.cr).BitLen() > 128 {
			return Projection{}, blocked
		}
		out.Events = append(out.Events, e)
	}
	for _, a := range s.Accounts {
		id := f.Accounts[a.ID]
		v := totals[id]
		out.Positions = append(out.Positions, Position{a.ID, id, a.Asset, Totals{v.dp.String(), v.cp.String(), v.dr.String(), v.cr.String()}})
	}
	return out, ctx.Err()
}
func graph(b *Business, f Financial) ([]string, bool) {
	for id, label := range b.Labels {
		if !identifier.MatchString(id) || len(label) == 0 || len(label) > 256 || !utf8.ValidString(label) {
			return nil, false
		}
	}
	for ref, id := range b.Bindings {
		if f.Accounts[ref] == "" || b.Labels[id] == "" {
			return nil, false
		}
	}
	seen := map[Edge]bool{}
	for _, e := range b.Edges {
		if seen[e] || b.Labels[e.From] == "" || b.Labels[e.To] == "" {
			return nil, false
		}
		seen[e] = true
	}
	missing := []string{}
	for ref := range f.Accounts {
		if b.Bindings[ref] == "" {
			missing = append(missing, ref)
		}
	}
	slices.Sort(missing)
	return missing, identifier.MatchString(b.Version)
}

// Compare uses separately supplied observations. A local match does not
// establish who supplied the observations. Only an external reviewer can
// establish custody and attest the pinned packet.
func Compare(ctx context.Context, pins Pins, s Snapshot, f Financial, b *Business, observed *Projection, observedBusiness *Business) Report {
	r := Report{Pins: pins, Financial: "blocked", Business: "blocked"}
	if err := ctx.Err(); err != nil {
		r.Financial = "unknown"
		return r
	}
	if len(s.Accounts) > 1024 || len(s.Events) > 4096 || len(f.Accounts) > 1024 || len(s.Accounts) != len(f.Accounts) || pins.Source != digest(s) || pins.Financial != digest(f) {
		return r
	}
	p, err := project(ctx, s, f)
	if err != nil {
		if ctx.Err() != nil {
			r.Financial = "unknown"
		}
		return r
	}
	r.Projection = p
	r.Financial = "unknown"
	if observed != nil {
		r.Financial = "mismatch"
		if observed.Tenant == p.Tenant && slices.Equal(p.Events, observed.Events) && slices.Equal(p.Positions, observed.Positions) {
			r.Financial = "matched"
		}
	}
	if b == nil {
		if pins.Business == "omitted" && observedBusiness == nil {
			r.Business = "omitted"
		}
		return r
	}
	if len(b.Labels) > 1024 || len(b.Edges) > 4096 || len(b.Bindings) > 1024 || pins.Business != digest(b) {
		return r
	}
	missing, valid := graph(b, f)
	if !valid {
		return r
	}
	r.Unmapped = missing
	r.Business = "unknown"
	if observedBusiness != nil {
		r.Business = "mismatch"
		if _, ok := graph(observedBusiness, f); ok && digest(observedBusiness) == pins.Business {
			r.Business = "matched"
		}
	}
	return r
}
