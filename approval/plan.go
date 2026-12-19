package approval

import (
	"context"
	"github.com/abakuc/latinum/internal/book"
)

type Preview struct {
	TransferID string    `json:"transferId"`
	Plan       book.Plan `json:"plan"`
	Digest     string    `json:"digest"`
	Required   int32     `json:"required"`
}

func (e *Engine) resolve(scope string, r book.Request, prior map[string]book.Plan) (book.Plan, error) {
	p, err := book.Resolve(scope, e.directory.Chart(scope), r, prior)
	if err != nil {
		return p, ErrRefused
	}
	return p, nil
}

func (e *Engine) validatePlan(scope string, x Item, prior map[string]book.Plan) error {
	if x.Plan == nil {
		return nil
	}
	r := x.Plan.Request
	if r.Template == "reversal" {
		r.Postings = nil
	}
	p, err := e.resolve(scope, r, prior)
	if err != nil || book.Hash(p) != book.Hash(*x.Plan) || book.Number(p.Amount) != int64(x.Amount) {
		return ErrRefused
	}
	return nil
}

func committed(s State) map[string]book.Plan {
	plans := map[string]book.Plan{}
	for _, x := range s.Items {
		if x.Status == "released" && x.Plan != nil {
			plans[x.ID] = *x.Plan
		}
	}
	return plans
}

func (e *Engine) Preview(ctx context.Context, s State, a Actor, c Command, now int64) (Preview, error) {
	if !s.current(e.directory, a, now) || !s.Enabled || c.Request == nil || !identifier.MatchString(c.ID) || !e.permit(s.Scope, a.Person, "propose", Item{Maker: a.Person, Seal: "preview"}) {
		return Preview{}, ErrRefused
	}
	for _, x := range s.Items {
		if x.ID == c.ID || x.Plan != nil && x.Plan.Reference == c.Request.Reference {
			return Preview{}, ErrRefused
		}
	}
	p, err := e.resolve(s.Scope, *c.Request, committed(s))
	if err != nil {
		return Preview{}, err
	}
	required := e.required(ctx, s, now, book.Number(p.Amount))
	if required != 1 && required != 2 {
		return Preview{}, ErrRefused
	}
	return Preview{c.ID, p, digest("plan", s.Scope, s.Generation, c.ID, a.Person, p, required), required}, nil
}

// A local review floor may only strengthen a positive Wasm decision.
// In particular it cannot recover a refused or over-limit instruction.
func (e *Engine) required(ctx context.Context, s State, now, amount int64) int32 {
	required := e.decision(ctx, s.Scope, "quorum", uint64(e.spent(ctx, s, now)), uint64(amount), 0, 0)
	if required == 1 && s.Active != nil && s.Active.AlwaysDual {
		return 2
	}
	return required
}
