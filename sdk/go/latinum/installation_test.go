package latinum_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	l "github.com/abakuc/latinum/sdk/go/latinum"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestInstallation(t *testing.T) {
	root := os.Getenv("LATINUM_TEST_HOME")
	if root == "" {
		t.Skip("requires disposable installation")
	}
	dir := filepath.Join(root, "private")
	ctx := t.Context()
	pool := x509.NewCertPool()
	b, e := os.ReadFile(filepath.Join(dir, "cert.pem"))
	if e != nil || !pool.AppendCertsFromPEM(b) {
		t.Fatal("certificate")
	}
	connect := func(i int) *l.Client {
		c, e := l.ConnectLocal(ctx, l.Config{URL: "https://localhost", AllowedOrigin: "https://localhost", RootCAs: pool, Profile: os.Getenv("PROFILE"), Tenant: fmt.Sprintf("synthetic-%d", i+1), Token: func(context.Context) (string, error) {
			b, e := os.ReadFile(filepath.Join(dir, "tokens.json"))
			var tokens []string
			if e != nil || json.Unmarshal(b, &tokens) != nil || len(tokens) <= i {
				return "", l.ErrDenied
			}
			return tokens[i], nil
		}}, filepath.Join(dir, "api.sock"))
		if e != nil {
			t.Fatal("connect", e)
		}
		t.Cleanup(c.Close)
		return c
	}
	c := connect(0)
	other := connect(1)
	const id = uint32(90001)
	send := func(v l.Instruction) {
		v.Ledger = id
		if e := c.Submit(ctx, v); e != nil {
			t.Fatal(v.Request, e)
		}
	}
	send(l.Instruction{Kind: "ledger", Asset: "GBP", Request: "L"})
	send(l.Instruction{Kind: "account", Account: "a", Normal: "debit", Request: "A"})
	send(l.Instruction{Kind: "account", Account: "b", Normal: "credit", Request: "B"})
	if defs, e := other.Ledgers(ctx); e != nil || len(defs) != 0 {
		t.Fatal("scope", defs, e)
	}
	pay := l.Instruction{Kind: "transfer", Request: "P", Ledger: id, Debit: "a", Credit: "b", Amount: "7"}
	if e := other.Submit(ctx, pay); !errors.Is(e, l.ErrConflict) {
		t.Fatal("cross-scope", e)
	}
	lostAck(t, c, pay)
	send(pay)
	changed := pay
	changed.Amount = "8"
	if !errors.Is(c.Submit(ctx, changed), l.ErrConflict) {
		t.Fatal("conflict")
	}
	for _, k := range []string{"post", "void", "partial"} {
		hold := pay
		hold.Kind = "reserve"
		hold.Request = "hold-" + k
		send(hold)
		settle := l.Instruction{Kind: k, Request: k, Pending: hold.Request}
		if k == "partial" {
			settle.Amount = "3"
		}
		send(settle)
	}
	pair := pay
	pair.Kind = "linked"
	pair.Request = "pair"
	pair.SecondDebit = "a"
	pair.SecondCredit = "b"
	pair.SecondAmount = "4"
	send(pair)
	send(pair)
	var wg sync.WaitGroup
	for i := 0; i < 70; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := pay
			v.Request = fmt.Sprintf("parallel-%d", i)
			if err := c.Submit(ctx, v); err != nil {
				t.Error(v.Request, err)
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	page, e := c.Statement(ctx, id, 0, 0)
	if e != nil || page.End != 81 || page.Next != 64 {
		t.Fatal("page", e, page.End, page.Next)
	}
	later := pay
	later.Request = "after"
	send(later)
	restart := func(from, to string, store bool) {
		t.Helper()
		if store {
			if err := os.WriteFile(filepath.Join(root, "restart-store"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Rename(filepath.Join(dir, "api"), filepath.Join(dir, to)); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, "api")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "restart"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 120; i++ {
			if _, e := os.Stat(filepath.Join(root, "restart")); os.IsNotExist(e) {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if _, e := os.Stat(filepath.Join(root, "restart")); !os.IsNotExist(e) {
			t.Fatal("no restart")
		}
		c = connect(0)
	}
	// A restart of the host and store keeps the installation.
	same := filepath.Join(dir, "same")
	body, e := os.ReadFile(filepath.Join(dir, "api"))
	if e != nil || os.WriteFile(same, body, 0700) != nil {
		t.Fatal("copy host", e)
	}
	restart("same", "current", true)
	send(pay)
	rest, e := c.Statement(ctx, id, page.Next, page.End)
	if e != nil || rest.Next != page.End {
		t.Fatal("page recovery", e)
	}
	seen := map[string]bool{}
	for _, v := range append(page.Entries, rest.Entries...) {
		if seen[v.Request] || v.Request == "after" {
			t.Fatal("unstable page")
		}
		seen[v.Request] = true
	}
	result, e := c.Reconcile(ctx, id)
	if e != nil || len(result.Accounts) != 2 || result.Accounts[0].DebitsPosted != "525" || result.Accounts[1].CreditsPosted != "525" || result.Accounts[1].CreditsPending != "0" {
		t.Fatal(result, e)
	}
	t.Log("82 instructions, 525 posted, no pending after restart and duplicate replay")

	neverMinus(t, c)
	result, e = c.Reconcile(ctx, id)
	if e != nil {
		t.Fatal(e)
	}

	// The older host cannot read protected accounts or refusals. It must stop
	// instead of posting. Nothing changes, and the current host continues.
	restart("previous", "newest", false)
	older := pay
	older.Request = "rollback"
	if e := c.Submit(ctx, older); !errors.Is(e, l.ErrUnknown) {
		t.Fatal("older host accepted a newer journal", e)
	}
	if _, e := c.Reconcile(ctx, id); !errors.Is(e, l.ErrUnknown) {
		t.Fatal("older host reconciled a newer journal", e)
	}
	// A second tenant has no journal yet, so the older host can write one.
	upgrade(t, func() *l.Client { return connect(1) }, func() { restart("newest", "previous", false) })
	again, e := c.Reconcile(ctx, id)
	if e != nil || !reflect.DeepEqual(again, result) {
		t.Fatal("rollback changed reconciliation", e)
	}
	reviewBoundary(t, dir, c, pay)
}

// neverMinus uses only the public client and its own ledger, so that its holds
// do not use the hourly limit of the other comparisons.
func neverMinus(t *testing.T, c *l.Client) {
	t.Helper()
	ctx := t.Context()
	const id = uint32(90003)
	for _, v := range []l.Instruction{
		{Kind: "ledger", Asset: "GBP", Request: "minus-L", Ledger: id},
		{Kind: "account", Account: "a", Normal: "debit", Request: "minus-A", Ledger: id},
		{Kind: "account", Account: "b", Normal: "credit", Request: "minus-B", Ledger: id},
		{Kind: "transfer", Request: "issue", Ledger: id, Debit: "a", Credit: "b", Amount: "525"},
	} {
		if e := c.Submit(ctx, v); e != nil {
			t.Fatal(v.Request, e)
		}
	}
	if e := c.Requires(ctx, "never-minus"); e != nil {
		t.Fatal(e)
	}
	over := l.Instruction{Kind: "transfer", Request: "over", Ledger: id, Debit: "b", Credit: "a", Amount: "526"}
	held := over
	held.Kind, held.Request = "reserve", "over-hold"
	for _, v := range []l.Instruction{over, over, held} {
		if e := c.Submit(ctx, v); !errors.Is(e, l.ErrRefused) {
			t.Fatal(v.Request, e)
		}
	}
	changed := over
	changed.Amount = "1"
	if e := c.Submit(ctx, changed); !errors.Is(e, l.ErrConflict) {
		t.Fatal("reused refusal", e)
	}
	all := over
	all.Kind, all.Request, all.Amount = "reserve", "all", "525"
	if e := c.Submit(ctx, all); e != nil {
		t.Fatal("exact funds", e)
	}
	one := over
	one.Request, one.Amount = "one", "1"
	if e := c.Submit(ctx, one); !errors.Is(e, l.ErrRefused) {
		t.Fatal("held funds spent", e)
	}
	if e := c.Submit(ctx, l.Instruction{Kind: "void", Request: "release", Pending: "all", Ledger: id}); e != nil {
		t.Fatal(e)
	}
	page, e := c.Refusals(ctx, id, 0, 0)
	if e != nil || page.End != 3 || page.Entries[0].Instruction != over || page.Entries[0].Codes[0] != "exceeds_credits" {
		t.Fatal("refusals", page, e)
	}
	got, e := c.Reconcile(ctx, id)
	if e != nil || got.Accounts[0].DebitsPosted != "525" || got.Accounts[0].CreditsPending != "0" || got.Accounts[1].CreditsPosted != "525" || got.Accounts[1].DebitsPending != "0" {
		t.Fatal(got, e)
	}
	t.Log("exact funds held, one unit more refused, tenant continued")
}

// upgrade writes a journal with the older host, then reads it with the current one.
func upgrade(t *testing.T, connect func() *l.Client, install func()) {
	t.Helper()
	ctx := t.Context()
	const id = uint32(90002)
	c := connect()
	pay := l.Instruction{Kind: "transfer", Request: "old-pay", Ledger: id, Debit: "a", Credit: "b", Amount: "9"}
	hold := pay
	hold.Kind, hold.Request, hold.Amount = "reserve", "old-hold", "4"
	for _, v := range []l.Instruction{
		{Kind: "ledger", Asset: "GBP", Request: "L", Ledger: id},
		{Kind: "account", Account: "a", Normal: "debit", Request: "A", Ledger: id},
		{Kind: "account", Account: "b", Normal: "credit", Request: "B", Ledger: id}, pay, hold,
	} {
		if e := c.Submit(ctx, v); e != nil {
			t.Fatal("older host", v.Request, e)
		}
	}
	before, e := c.Reconcile(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	install()
	c = connect()
	after, e := c.Reconcile(ctx, id)
	if e != nil || !reflect.DeepEqual(after, before) {
		t.Fatal("upgrade changed reconciliation", after, e)
	}
	if e := c.Submit(ctx, pay); e != nil {
		t.Fatal("older receipt", e)
	}
	next := pay
	next.Request = "new-pay"
	if e := c.Submit(ctx, next); !errors.Is(e, l.ErrConflict) {
		t.Fatal("unprotected account used", e)
	}
	if e := c.Submit(ctx, l.Instruction{Kind: "post", Request: "old-post", Pending: "old-hold", Ledger: id}); e != nil {
		t.Fatal("existing hold", e)
	}
	done, e := c.Reconcile(ctx, id)
	if e != nil || done.Accounts[1].CreditsPosted != "13" || done.Accounts[1].CreditsPending != "0" {
		t.Fatal(done, e)
	}
	t.Log("journal of the older host reconciles, its hold resolves and new transfers are refused")
}
