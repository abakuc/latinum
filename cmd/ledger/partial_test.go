package main

import (
	"context"
	tb "github.com/tigerbeetle/tigerbeetle-go"
	"strings"
	"testing"
)

const hold70 = `{"kind":"reserve","ledger":80001,"requestId":"H","debit":"a","credit":"b","amount":"70"}`
const take41 = `{"kind":"partial","ledger":80001,"requestId":"P41","pendingId":"H","amount":"41"}`

func limits(t *testing.T, s *entryHost) {
	t.Helper()
	for _, amt := range []string{"0", "01", "0.1", "70", "71", "340282366920938463463374607431768211456"} {
		call(t, s, "operator", "/transfers", strings.Replace(take41, `"41"`, `"`+amt+`"`, 1), 409)
	}
	call(t, s, "viewer", "/transfers", take41, 403)
	call(t, s, "operator", "/transfers", strings.Replace(take41, "80001", "80002", 1), 409)
}
func resolved(t *testing.T, s *entryHost) {
	t.Helper()
	call(t, s, "operator", "/transfers", take41, 200)
	call(t, s, "operator", "/transfers", strings.Replace(take41, `"41"`, `"42"`, 1), 409)
	call(t, s, "operator", "/transfers", strings.Replace(take41, "P41", "other", 1), 409)
	for _, kind := range []string{"post", "void"} {
		call(t, s, "operator", "/transfers", `{"kind":"`+kind+`","ledger":80001,"requestId":"again","pendingId":"H"}`, 409)
	}
}
func TestCapture(t *testing.T) {
	f := new(fake)
	m := &memory{data: map[string]string{}}
	s := host(m, f)
	call(t, s, "admin", "/ledgers", ledger, 200)
	call(t, s, "admin", "/accounts", first, 200)
	call(t, s, "admin", "/accounts", second, 200)
	call(t, s, "operator", "/transfers", hold70, 200)
	before := m.writes
	limits(t, s)
	if m.writes != before || len(f.transfers) != 1 {
		t.Fatal("refusal wrote")
	}
	call(t, s, "operator", "/transfers", take41, 503)
	if len(f.transfers) != 2 || !f.transfers[1].TransferFlags().PostPendingTransfer || f.transfers[1].Amount != tb.ToUint128(41) || f.transfers[1].PendingID != f.transfers[0].ID {
		t.Fatal("posting")
	}
	f.accounts[0].DebitsPosted = tb.ToUint128(41)
	f.accounts[1].CreditsPosted = tb.ToUint128(41)
	resolved(t, host(m, f))
	call(t, s, "viewer", check, "", 200)
	f.accounts[0].DebitsPending = tb.ToUint128(29)
	call(t, s, "viewer", check, "", 409)
}

type interrupted struct{ profile }

func (i interrupted) call(ctx context.Context, path string, args ...string) (string, error) {
	if path == "commit" && strings.HasPrefix(args[0], "reg-done-") {
		return "", unknown
	}
	return i.profile.call(ctx, path, args...)
}
func comparePartial(t *testing.T, s *entryHost, db tb.Client, verify func(string, string)) {
	t.Helper()
	call(t, s, "operator", "/transfers", hold70, 200)
	limits(t, s)
	verify("9007199254741000", "70")
	call(t, host(interrupted{}, db), "operator", "/transfers", take41, 503)
	call(t, s, "viewer", check, "", 503)
	// Bypass the host projection. Read both original and resolution from
	// TigerBeetle before allowing the host to recover its missing receipt.
	held := engineID("alpha", 80001, "transfer", "H")
	posted := engineID("alpha", 80001, "transfer", "P41")
	rows, err := db.LookupTransfers([]tb.Uint128{held, posted})
	if err != nil || len(rows) != 2 || rows[0].ID != held || rows[0].Amount != tb.ToUint128(70) || !rows[0].TransferFlags().Pending || rows[1].ID != posted || rows[1].PendingID != held || rows[1].Amount != tb.ToUint128(41) || !rows[1].TransferFlags().PostPendingTransfer {
		t.Fatal("resolution lookup", err)
	}
	a, err := db.LookupAccounts([]tb.Uint128{rows[0].DebitAccountID, rows[0].CreditAccountID})
	if err != nil || len(a) != 2 || a[0].DebitsPosted != tb.ToUint128(9007199254741041) || a[1].CreditsPosted != a[0].DebitsPosted || a[0].DebitsPending != tb.ToUint128(0) || a[1].CreditsPending != tb.ToUint128(0) {
		t.Fatal("unreleased remainder", err)
	}
	resolved(t, host(profile{}, db))
	verify("9007199254741041", "0")
	t.Log("direct lookup verified hold=70 capture=41 released=29 pending=0, retry recovered")
}
