package cdc

import (
	"encoding/json"
	tb "github.com/tigerbeetle/tigerbeetle-go"
	"strings"
	"testing"
)

func TestReceiptFields(t *testing.T) {
	const body = `{"type":"two_phase_pending","timestamp":"91","ledger":202,"transfer":{"id":1,"amount":1000,"timestamp":"91","code":3},"debit_account":{"id":2},"credit_account":{"id":3}}`
	x := tb.Transfer{ID: tb.ToUint128(1), Amount: tb.ToUint128(1000), Timestamp: 91, Ledger: 202, Code: 3, Flags: tb.TransferFlags{Pending: true}.ToUint16(), DebitAccountID: tb.ToUint128(2), CreditAccountID: tb.ToUint128(3)}
	valid := func(s string) bool {
		var e event
		return unambiguous([]byte(s)) && json.Unmarshal([]byte(s), &e) == nil && matches(e, x)
	}
	if !valid(body) {
		t.Fatal("valid receipt rejected")
	}
	for k, v := range map[string]string{"1000": "1001", "202": "201", "pending": "posted", `"id":2`: `"id":3`, `"id":3`: `"id":2`, `"id":1`: `"id":9,"ID":1`, `"amount":1000`: `"amount":999,"amount":1000`, "91": "92"} {
		if valid(strings.Replace(body, k, v, 1)) {
			t.Error(k)
		}
	}
}
