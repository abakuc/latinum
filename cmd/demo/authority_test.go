package main

import (
	tb "github.com/tigerbeetle/tigerbeetle-go"
	"testing"
)

func TestAuthority(t *testing.T) {
	id := tb.ToUint128
	x := tb.Transfer{ID: id(102), Code: 1, Ledger: 1, DebitAccountID: id(2), CreditAccountID: id(3), Amount: id(2500)}
	proposal := sealedProposal(100)
	release := proposal + "|checker|release"
	records := map[string]string{}
	read := func(key string) string { return records[key] }
	if authorised(x, read) {
		t.Fatal("missing authority")
	}
	for _, k := range []string{"proposal", "audit-proposal"} {
		records[k] = proposal
	}
	for _, k := range []string{"decision", "audit-decision", "charge", "dispatch"} {
		records[k] = release
	}
	if !authorised(x, read) {
		t.Fatal("complete release refused")
	}
	for k, v := range records {
		records[k] = "cancelled"
		if authorised(x, read) {
			t.Fatal(k)
		}
		records[k] = v
	}
	for _, edit := range []func(*tb.Transfer){
		func(y *tb.Transfer) { y.ID = id(103) }, func(y *tb.Transfer) { y.Amount = id(2501) }, func(y *tb.Transfer) { y.Flags = 1 },
		func(y *tb.Transfer) { y.Code = 2 }, func(y *tb.Transfer) { y.Ledger = 2 }, func(y *tb.Transfer) { y.CreditAccountID = id(4) },
		func(y *tb.Transfer) { y.UserData64 = 1 },
	} {
		changed := x
		edit(&changed)
		if authorised(changed, read) {
			t.Fatal("changed payload")
		}
	}
}
