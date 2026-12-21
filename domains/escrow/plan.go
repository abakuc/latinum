// Package escrow implements the historical sandbox's chart and revision-one
// templates. It cannot submit, approve or settle a transfer.
package escrow

import (
	"strconv"

	"github.com/abakuc/latinum/internal/book"
)

const (
	Funding = iota
	Held
	Beneficiary
	ReservedCount
)

// Slot order is part of the persisted account ID and signed plan formats.
func slots() []book.Slot {
	return []book.Slot{
		Funding:     {Address: "funding", Kind: "asset"},
		Held:        {Address: "escrow", Kind: "liability"},
		Beneficiary: {Address: "beneficiary", Kind: "liability"},
	}
}

func Accounts(scope string, custom book.Chart) ([]book.Account, error) {
	return book.Accounts(scope, custom, slots()...)
}

func Templates() []string { return []string{"payment", "split", "refund", "reversal"} }

// Instruction recovers the original request. A reversal derives its legs
// from outstanding postings and never accepts caller-supplied legs.
func Instruction(p book.Plan) book.Request {
	r := p.Request
	if r.Template == "reversal" {
		r.Postings = nil
	}
	return r
}

func Seed(amount string) book.Posting {
	return book.Posting{Debit: "funding", Credit: "escrow", Amount: amount}
}
func Quick(amount string) book.Posting {
	return book.Posting{Debit: "escrow", Credit: "beneficiary", Amount: amount}
}

// Resolve applies the escrow restrictions to a bounded financial plan.
func Resolve(scope string, chart book.Chart, r book.Request, prior map[string]book.Plan) (book.Plan, error) {
	bad := func() (book.Plan, error) { return book.Plan{}, book.ErrPlan }
	n := len(r.Postings)
	switch r.Template {
	case "payment", "split":
		if r.Original != "" || n == 0 || n > 16 || (r.Template == "payment") != (n == 1) {
			return bad()
		}
		for _, p := range r.Postings {
			if p.Debit != "escrow" || p.Credit == "funding" || p.Debit == p.Credit {
				return bad()
			}
		}
	case "refund", "reversal":
		original, ok := prior[r.Original]
		if !ok || original.Original != "" || original.Scope != scope {
			return bad()
		}
		remaining := map[string]int64{}
		for _, p := range original.Postings {
			remaining[p.Credit] += book.Number(p.Amount)
		}
		for _, x := range prior {
			if x.Original == r.Original {
				for _, p := range x.Postings {
					remaining[p.Debit] -= book.Number(p.Amount)
				}
			}
		}
		if r.Template == "reversal" {
			if n != 0 {
				return bad()
			}
			for _, p := range original.Postings {
				if v := remaining[p.Credit]; v > 0 {
					r.Postings = append(r.Postings, book.Posting{Debit: p.Credit, Credit: "escrow", Amount: strconv.FormatInt(v, 10)})
					remaining[p.Credit] = 0
				}
			}
		} else {
			if n == 0 || n > 16 {
				return bad()
			}
			for _, p := range r.Postings {
				remaining[p.Debit] -= book.Number(p.Amount)
				if p.Credit != "escrow" || remaining[p.Debit] < 0 {
					return bad()
				}
			}
		}
	default:
		return bad()
	}
	plan, err := book.Build(scope, chart, r, prior, slots()...)
	if err != nil {
		return bad()
	}
	for _, a := range plan.Accounts {
		if a.Normal != "credit" {
			return bad()
		}
	}
	return plan, nil
}
