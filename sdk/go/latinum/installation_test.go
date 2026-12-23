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
		send(pay)
	}
	restart("previous", "current", true)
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
	restart("current", "previous", false)
	upgraded, e := c.Reconcile(ctx, id)
	if e != nil || !reflect.DeepEqual(upgraded, result) {
		t.Fatal("upgrade changed reconciliation", e)
	}
	t.Log("82 instructions, 525 posted, no pending after restart and duplicate replay")
	reviewBoundary(t, dir, c, pay)
}
