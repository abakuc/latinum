package approval

import (
	"context"

	"github.com/abakuc/latinum/internal/asset"
	"github.com/abakuc/latinum/internal/book"
)

// Released verifies the immutable release records, including the historical
// exposure at each vote. A later generation cannot undo a committed release.
func (e *Engine) Released(ctx context.Context, s State) ([]Item, error) {
	if !validScope(s.Scope) || len(s.Outbox) != len(s.Charges) || s.Limit != asset.Limit(s.Scope) {
		return nil, ErrRefused
	}
	rows := map[string]Item{}
	for _, x := range s.Items {
		if _, ok := rows[x.ID]; ok || !identifier.MatchString(x.ID) {
			return nil, ErrRefused
		}
		rows[x.ID] = x
	}
	for _, c := range s.Closures {
		if x, ok := rows[c.ID]; !ok || x.Status != "refused" {
			return nil, ErrRefused
		}
	}
	priorPlans := map[string]book.Plan{}
	var out []Item
	for i, intent := range s.Outbox {
		x, ok := rows[intent.ID]
		if ok && x.Generation == s.Generation && s.Active != nil && s.Active.AlwaysDual && x.Required != 2 {
			return nil, ErrRefused
		}
		c := s.Charges[i]
		if !ok || (x.Status != "released" && (x.Status != "refused" || !e.closure(s, x, s.Charges[i]))) || x.Seal != intent.Seal || x.seal(s.Scope) != intent.Seal || c.ID != x.ID || c.Amount != x.Amount ||
			c.At < x.Created || c.At >= x.Expires || c.At > s.Clock || x.Expires-x.Created != 900000 || x.Generation > s.Generation ||
			!e.permit(s.Scope, x.Maker, "propose", x) || len(x.Votes) != int(x.Required) || x.Required < 1 || x.Required > 2 {
			return nil, ErrRefused
		}
		for j, p := range x.Votes {
			if !e.permit(s.Scope, p, "approve", x) || j > 0 && p == x.Votes[0] {
				return nil, ErrRefused
			}
		}
		prior := s
		prior.Charges = s.Charges[:i]
		if e.decision(ctx, s.Scope, "quorum", uint64(e.spent(ctx, prior, c.At)), uint64(x.Amount), uint64(x.Required), uint64(len(x.Votes))) != 1 {
			return nil, ErrRefused
		}
		if err := e.validatePlan(s.Scope, x, priorPlans); err != nil {
			return nil, err
		}
		if x.Plan != nil && !e.templateStep(ctx, 55, 3, 1, 79) {
			return nil, ErrRefused
		}
		if x.Plan != nil {
			priorPlans[x.ID] = *x.Plan
		}
		out = append(out, x)
		delete(rows, x.ID)
	}
	for _, x := range rows {
		if x.Status == "released" || x.Status == "refused" {
			return nil, ErrRefused
		}
	}
	return out, nil
}
