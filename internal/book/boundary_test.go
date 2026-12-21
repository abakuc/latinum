package book

import (
	"slices"
	"testing"
)

func TestIndependentChart(t *testing.T) {
	const scope = "north/eur7"
	empty, err := Accounts(scope, nil)
	if err != nil || len(empty) != 0 {
		t.Fatal("implicit accounts", empty, err)
	}
	chart := Chart{"a:1": "asset", "b:2": "liability"}
	r := Request{Template: "movement", Reference: "external-1", Postings: []Posting{{"a:1", "b:2", "1"}}}
	p, err := Build(scope, chart, r, nil)
	if err != nil || p.Amount != "1" || len(p.Accounts) != 2 || p.Accounts[0].Normal != "debit" || p.Accounts[1].Normal != "credit" {
		t.Fatal(p, err)
	}
	// A user-defined label is opaque. It cannot change the underlying IDs.
	r.Template = "collection"
	other, err := Build(scope, chart, r, nil)
	if err != nil || !slices.Equal(p.Accounts, other.Accounts) {
		t.Fatal(other, err)
	}
	if _, err = Build(scope, chart, r, map[string]Plan{"old": p}); err == nil {
		t.Fatal("duplicate reference")
	}
	for _, bad := range []Posting{
		{"a:1", "a:1", "1"}, {"a:1", "unknown", "1"}, {"a:1", "b:2", "0"},
		{"a:1", "b:2", "0.0000001"}, {"a:1", "b:2", "1000000001"},
	} {
		r.Postings[0] = bad
		if _, err = Build(scope, chart, r, nil); err == nil {
			t.Fatal("invalid posting", bad)
		}
	}
	if _, err = Accounts(scope, chart, Slot{"one", "asset"}, Slot{"one", "expense"}); err == nil {
		t.Fatal("duplicate historical slot")
	}
	if _, err = Accounts(scope, chart, Slot{"a:1", "asset"}); err == nil {
		t.Fatal("historical slot overlaps chart")
	}
}
