package escrow

import (
	"testing"

	"github.com/abakuc/latinum/internal/book"
)

func TestPlan(t *testing.T) {
	const scope = "north/jpy7"
	chart := book.Chart{"revenue:fees": "revenue", "asset:store": "asset"}
	r := book.Request{Template: "split", Reference: "inv", Metadata: map[string]string{"via": "web"}, Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "11"}, {Debit: "escrow", Credit: "revenue:fees", Amount: "7"}}}
	p, err := Resolve(scope, chart, r, nil)
	if err != nil || p.Amount != "18" || p.Currency != "JPY" || p.Scale != 7 {
		t.Fatal(p, err)
	}
	prior := map[string]book.Plan{"sale": p}
	if _, err = Resolve(scope, chart, r, prior); err == nil {
		t.Fatal("duplicate reference")
	}
	r.Metadata["via"] = "other"
	for _, bad := range []string{"0", "01", "-1", "0.0001", "1e2", "1000000000", "18446744073709551615"} {
		r.Postings[0].Amount = bad
		if _, err = Resolve(scope, chart, r, nil); err == nil {
			t.Fatal(bad)
		}
	}
	if p.Metadata["via"] != "web" || p.Postings[0].Amount != "11" {
		t.Fatal("mutable plan")
	}
	for _, to := range []string{"asset:store", "missing", "escrow", "funding"} {
		if _, err = Resolve(scope, chart, book.Request{Template: "payment", Reference: "x", Postings: []book.Posting{{Debit: "escrow", Credit: to, Amount: "1"}}}, nil); err == nil {
			t.Error(to)
		}
	}
	back := book.Request{Template: "refund", Reference: "partial", Original: "sale", Postings: []book.Posting{{Debit: "beneficiary", Credit: "escrow", Amount: "10"}}}
	prior["first"], err = Resolve(scope, chart, back, prior)
	if err != nil {
		t.Fatal(err)
	}
	back.Reference = "second"
	if _, err = Resolve(scope, chart, back, prior); err == nil {
		t.Fatal("excessive refund")
	}
	rev := book.Request{Template: "reversal", Reference: "rest", Original: "sale"}
	if _, err = Resolve("south/jpy7", chart, rev, prior); err == nil {
		t.Fatal("scope")
	}
	prior["final"], err = Resolve(scope, chart, rev, prior)
	if err != nil || prior["final"].Amount != "8" {
		t.Fatal(err)
	}
	rev.Reference = "again"
	if _, err = Resolve(scope, chart, rev, prior); err == nil {
		t.Fatal("repeated reversal")
	}
}
