package main

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// SHA-256 of the fixture directory, broker, upstream, Cedar policy and schema,
// in that order with a NUL after each file. The sender pins its own expectation.
const authorityPolicy = "c9f21531018e9cef02e55f5bdfe67d26b1490f2aa3a0f3b2e28bb0f0c71b2035"

func sealedProposal(deadline int64) string {
	order := fmt.Sprintf(`{"tenant":"synthetic","ledger":"1","author":"maker","policy":"%s","generation":1,"required":1,"payment":{"key":"%s","transfer":"102","asset":"GBP","from":"2","to":"3","amount":"2500","fee":"0","established":true,"exemption":false,"deadline":%d}}`, authorityPolicy, intent, deadline)
	return fmt.Sprintf("v1|%s|%s|%x|maker|%d", intent, authorityPolicy, sha256.Sum256([]byte(order)), deadline)
}

// The deadline applies at release. Subsequent recovery must keep the same ID.
func authorised(x tb.Transfer, read func(string) string) bool {
	id := tb.ToUint128
	if x != (tb.Transfer{ID: id(102), Code: 1, Ledger: 1, DebitAccountID: id(2), CreditAccountID: id(3), Amount: id(2500)}) {
		return false
	}
	proposal := read("proposal")
	fields := strings.Split(proposal, "|")
	if len(fields) != 6 {
		return false
	}
	deadline, err := strconv.ParseInt(fields[5], 10, 64)
	if err != nil || deadline <= 0 || proposal != sealedProposal(deadline) || read("audit-proposal") != proposal {
		return false
	}
	for _, key := range []string{"decision", "audit-decision", "charge", "dispatch"} {
		if read(key) != proposal+"|checker|release" {
			return false
		}
	}
	return true
}
