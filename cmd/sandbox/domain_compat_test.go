package main

import (
	"testing"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/book"
	"github.com/abakuc/latinum/internal/settle"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// Captured on a9dda35 before extracting the reference package. Include
// ordered accounts, backend flags, quick transfers, plans and linked legs.
// The first digest is the original one. It must still match with the two flags
// taken off again, so protection is the only difference from that capture.
func TestEscrowWireCompatibility(t *testing.T) {
	for want, layout := range map[string]func([]tb.Account) []tb.Account{
		"085220af9bc0ec03f58d5d414b4cc03dc17a88337f89d6b563e6f971fbb90937": unprotect,
		"843a3e3f773035a8bf7ec3939e9f074547c39f72d9cc471d36a96fc8eddd99f3": func(rows []tb.Account) []tb.Account { return rows },
	} {
		if got := wire(t, layout); got != want {
			t.Fatal(got)
		}
	}
}
func wire(t *testing.T, layout func([]tb.Account) []tb.Account) string {
	t.Helper()
	var records []any
	for _, scope := range []string{"north/gbp", "south/gbp", "north/gbp7", "south/eur7", "north/jpy7"} {
		extra := book.Chart{"revenue:fees": "revenue", "asset:bank": "asset"}
		names, rows, err := chart(scope, extra)
		if err != nil {
			t.Fatal(err)
		}
		hold, post := fields(scope, approval.Item{ID: "test", Amount: 11, Seal: "seal"})
		records = append(records, names, layout(rows), hold, post)
		if scope == "north/gbp" || scope == "south/gbp" {
			continue
		}
		prior := map[string]book.Plan{}
		for _, r := range []book.Request{
			{Template: "payment", Reference: "pay", Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "1"}}},
			{Template: "split", Reference: "sale", Metadata: map[string]string{"ref": "inv"}, Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "11"}, {Debit: "escrow", Credit: "revenue:fees", Amount: "7"}}},
			{Template: "refund", Reference: "partial", Original: "sale", Postings: []book.Posting{{Debit: "beneficiary", Credit: "escrow", Amount: "3"}}},
			{Template: "reversal", Reference: "rest", Original: "sale"},
		} {
			p, err := escrow.Resolve(scope, extra, r, prior)
			if err != nil {
				t.Fatal(err)
			}
			h, s := settle.Batches(p, r.Reference, "seal")
			records = append(records, p, h, s)
			prior[r.Reference] = p
		}
	}
	return book.Hash(records)
}
