package main

import (
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	const body = `{"timestamp":"18446744073709551614","type":"single_phase","ledger":1,"debit_account":{"id":"2"},"credit_account":{"id":"3"},"transfer":{"id":"340282366920938463463374607431768211454","amount":"2500","timestamp":"18446744073709551614","code":1}}`
	e, ok := parse([]byte(body))
	if !ok || e.Transfer.ID.String() != "340282366920938463463374607431768211454" {
		t.Fatal("lost transfer identity")
	}
	for _, invalid := range []string{
		"{}", body + "{}",
		strings.Replace(body, `"id":"3"`, `"id":"2"`, 1),
		strings.Replace(body, `"amount":"2500"`, `"amount":"0"`, 1),
		strings.Replace(body, "single_phase", "two_phase_expired", 1),
		strings.Replace(body, "18446744073709551614", "2", 1),
		strings.ReplaceAll(body, "18446744073709551614", "18446744073709551616"),
		strings.Replace(body, `"ledger":1`, `"ledger":2`, 1),
		strings.Replace(body, `"code":1`, `"code":0`, 1),
	} {
		if _, ok := parse([]byte(invalid)); ok {
			t.Errorf("accepted %s", invalid)
		}
	}
}
