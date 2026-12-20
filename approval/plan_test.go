package approval

import (
	"github.com/abakuc/latinum/internal/book"
	"testing"
)

func TestRevalidateCompetingRefunds(t *testing.T) {
	const scope = "north/eur7"
	e := &Engine{templates: published()}
	prior := map[string]book.Plan{}
	sale, err := e.resolveRevision(scope, book.Request{Template: "payment", Reference: "orig", Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "15"}}}, 1, prior)
	if err != nil {
		t.Fatal(err)
	}
	prior["original"] = sale
	refunds := []Item{}
	for _, ref := range []string{"one", "two"} {
		plan, err := e.resolveRevision(scope, book.Request{Template: "refund", Original: "original", Reference: ref, Postings: []book.Posting{{Debit: "beneficiary", Credit: "escrow", Amount: "8"}}}, 1, prior)
		item := Item{Plan: &plan, Amount: 8}
		if err != nil || e.validatePlan(scope, item, prior) != nil {
			t.Fatal("initial validation")
		}
		refunds = append(refunds, item)
	}
	prior["one"] = *refunds[0].Plan
	if e.validatePlan(scope, refunds[1], prior) == nil {
		t.Fatal("stale refund released")
	}
}
