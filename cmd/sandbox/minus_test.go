package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/book"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// Every account of every scope is limited on its own normal side.
func TestSandboxAccountsAreProtected(t *testing.T) {
	names, rows, err := chart("north/gbp7", book.Chart{"revenue:fees": "revenue", "asset:bank": "asset"})
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range rows {
		f := a.AccountFlags()
		if f.DebitsMustNotExceedCredits != (names[i].Normal == "credit") || f.CreditsMustNotExceedDebits != (names[i].Normal == "debit") {
			t.Fatal(names[i], f)
		}
	}
	for _, c := range []struct {
		normal         string
		dp, dr, cp, cr uint64
		want           bool
	}{
		{"credit", 5, 0, 5, 0, false}, {"credit", 6, 0, 5, 0, true}, {"credit", 3, 3, 5, 0, true}, {"credit", 3, 2, 5, 9, false}, {"credit", 6, 0, 5, 9, true},
		{"debit", 5, 0, 5, 0, false}, {"debit", 5, 0, 6, 0, true}, {"debit", 5, 0, 3, 3, true}, {"debit", 5, 9, 3, 2, false}, {"debit", 5, 9, 6, 0, true},
	} {
		if minus(tb.Account{DebitsPosted: id(c.dp), DebitsPending: id(c.dr), CreditsPosted: id(c.cp), CreditsPending: id(c.cr)}, c.normal) != c.want {
			t.Fatal(c)
		}
	}
}

// An installation from before protection is still reconciled and never sent to.
func TestOlderSandboxIsReadOnly(t *testing.T) {
	w, c, s, _ := refusalScope(t)
	c.refuse = 0
	before, err := w.reconcile(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	c.accounts = unprotect(c.accounts)
	after, err := w.reconcile(t.Context(), s)
	if err != nil || !w.readonly {
		t.Fatal("older installation unreadable", err)
	}
	if !reflect.DeepEqual(after.Accounts, before.Accounts) || !reflect.DeepEqual(after.History, before.History) {
		t.Fatal("older installation reconciled differently")
	}
	// A release that was not sent before stays unsent.
	hold, _ := fields(s.Scope, s.Items[1])
	kept := c.rows
	c.rows = map[tb.Uint128]tb.Transfer{}
	for k, v := range kept {
		if v.ID != hold.ID && v.PendingID != hold.ID {
			c.rows[k] = v
		}
	}
	n := len(c.rows)
	if _, err = w.reconcile(t.Context(), s); err == nil || !strings.Contains(err.Error(), "predates account protection") || len(c.rows) != n {
		t.Fatal("older installation accepted a new transfer", err)
	}
	// One missing flag alone is a discrepancy, not an older installation.
	c.rows = kept
	_, rows, _ := chart(s.Scope, nil)
	rows[escrow.Funding].Flags = 0
	c.accounts = rows
	if _, err = w.reconcile(t.Context(), s); !errors.Is(err, mismatch) || w.readonly {
		t.Fatal("missing flag accepted", err)
	}
}
