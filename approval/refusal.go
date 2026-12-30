package approval

import (
	"context"
	"regexp"
	"slices"
)

// Closing a refused release (specs/refusal, option D). The ledger refused the
// release definitely, so nothing was posted or pending. An administrator of the
// scope who is not the maker closes it, bound to its seal, once the host has
// established that every hold and post ID is absent from the ledger. The item
// becomes "refused". Its outbox entry and charge stay, so the charge keeps
// counting toward the 24-hour limit and its reference stays consumed. A retry
// is a new instruction with a new ID, a new seal and full approval.

var refusalCode = regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")

func (r *Refusal) valid() bool {
	if r == nil || len(r.Codes) > 16 || r.Definite != (len(r.Codes) > 0) {
		return false
	}
	for _, c := range r.Codes {
		if !refusalCode.MatchString(c) {
			return false
		}
	}
	return true
}

// closable checks every guard of the Close rule against the snapshot before
// the action: the release is committed and still released, the seal matches,
// the person is a non-maker administrator, and the host facts are complete.
// A release that was never refused itself may be closed only when it depends on
// an original that is already closed: it was never sent and never may be.
func (e *Engine) closable(ctx context.Context, s State, x Item, person string, c Command, proof Evidence) bool {
	if x.Status != "released" || c.Seal == "" || x.Seal != c.Seal || x.seal(s.Scope) != c.Seal {
		return false
	}
	if e.directory.role(s.Scope, person) != "admin" || person == x.Maker {
		return false
	}
	r := proof.Refusal
	if !r.valid() || r.ID != x.ID || r.Seal != x.Seal || !r.Journal || !r.Absent {
		return false
	}
	released, err := e.Released(ctx, s)
	if err != nil || !slices.ContainsFunc(released, func(y Item) bool { return y.ID == x.ID }) {
		return false
	}
	if r.Definite {
		return true
	}
	return x.Plan != nil && x.Plan.Original != "" && closedIn(s, x.Plan.Original)
}

// closedIn reports whether id names a closed refusal in s.
func closedIn(s State, id string) bool {
	for _, y := range s.Items {
		if y.ID == id {
			return y.Status == "refused"
		}
	}
	return false
}

// Closed returns whether a released item has been closed as refused.
func Closed(x Item) bool { return x.Status == "refused" }

// DependsOnClosed reports whether a release refunds or reverses an original that
// is closed as refused. Such a release must never be sent.
func DependsOnClosed(s State, x Item) bool {
	return x.Plan != nil && x.Plan.Original != "" && closedIn(s, x.Plan.Original)
}

// closure validates the attributed record of a closed item.
func (e *Engine) closure(s State, x Item, charge Charge) bool {
	var found *Closure
	for i := range s.Closures {
		if s.Closures[i].ID != x.ID {
			continue
		}
		if found != nil {
			return false
		}
		found = &s.Closures[i]
	}
	if found == nil || e.directory.role(s.Scope, found.Person) != "admin" || found.Person == x.Maker ||
		found.At < charge.At || found.At > s.Clock || len(found.Codes) > 16 || len(found.Codes) == 0 && !DependsOnClosed(s, x) {
		return false
	}
	for _, code := range found.Codes {
		if !refusalCode.MatchString(code) {
			return false
		}
	}
	return true
}
