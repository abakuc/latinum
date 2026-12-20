package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/abakuc/latinum/approval"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

type memoryRegistry struct {
	sync.Mutex
	data map[string]string
}

func (m *memoryRegistry) read(_ context.Context, k string) (string, error) {
	m.Lock()
	defer m.Unlock()
	return m.data[k], nil
}
func (m *memoryRegistry) insert(_ context.Context, k, v, a, b string) error {
	m.Lock()
	defer m.Unlock()
	if m.data[k] == v {
		return nil
	}
	for _, key := range []string{k, a, b} {
		if m.data[key] != "" {
			return mismatch
		}
	}
	for _, key := range []string{k, a, b} {
		if key != "" {
			m.data[key] = v
		}
	}
	return nil
}

type testAccounts struct {
	sync.Mutex
	data map[tb.Uint128]tb.Account
}

func (m *testAccounts) LookupAccounts(ids []tb.Uint128) ([]tb.Account, error) {
	m.Lock()
	defer m.Unlock()
	var rows []tb.Account
	for _, k := range ids {
		if row, ok := m.data[k]; ok {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (m *testAccounts) CreateAccounts(rows []tb.Account) ([]tb.CreateAccountResult, error) {
	m.Lock()
	defer m.Unlock()
	for _, row := range rows {
		if _, ok := m.data[row.ID]; !ok {
			row.Timestamp = 1
			m.data[row.ID] = row
		}
	}
	return nil, nil
}

// Drop connectivity after a durable write, including any subsequent read.
type interrupted struct {
	registry
	accountStore
	cut  string
	lost bool
}

func (i *interrupted) insert(ctx context.Context, k, v, a, b string) error {
	if i.lost {
		return mismatch
	}
	err := i.registry.insert(ctx, k, v, a, b)
	if err == nil && strings.HasPrefix(k, "reg-"+i.cut+"-") {
		i.lost = true
		return mismatch
	}
	return err
}
func (i *interrupted) read(ctx context.Context, k string) (string, error) {
	if i.lost {
		return "", mismatch
	}
	return i.registry.read(ctx, k)
}
func (i *interrupted) CreateAccounts(rows []tb.Account) ([]tb.CreateAccountResult, error) {
	result, err := i.accountStore.CreateAccounts(rows)
	if err == nil && i.cut == "create" {
		i.lost = true
		return nil, mismatch
	}
	return result, err
}
func TestRegistrationInput(t *testing.T) {
	for _, body := range []string{
		`{"requestId":"r","currency":"GBP","balance":"0"}`,
		`{"requestId":"r","currency":"GBP","currency":"JPY"}`,
		`{"requestId":"r","currency":"gbp"}`,
		`{"requestId":"r","currency":"GBP","tenant":"south"}`,
		`{"requestId":"r","currency":"GBP"}{}`,
	} {
		if _, _, ok := parseRegistration(strings.NewReader(body), "north", false); ok {
			t.Fatal(body)
		}
	}
}
func TestRegistration(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("build decisions first")
	}
	wasm, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	engine, err := approval.New(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close(ctx)
	s := registrar{&memoryRegistry{data: map[string]string{}}, &testAccounts{data: map[tb.Uint128]tb.Account{}}, engine.CheckDirectory, func() bool { return true }}
	var client tb.Client
	if os.Getenv("LATINUM_REGISTRATION_PROFILE") == "1" {
		client = registrationReplica(t)
		defer client.Close()
		s.store = profileStore{}
		s.accounts = client
	}
	for n, cut := range []string{"intent", "pending", "create", "done"} {
		r, rows, ok := parseRegistration(strings.NewReader(fmt.Sprintf(`{"requestId":"r%d","currency":"AA%c"}`, n, 'A'+n)), "north", false)
		if !ok {
			t.Fatal(n)
		}
		fault := &interrupted{s.store, s.accounts, cut, false}
		broken := s
		broken.store = fault
		broken.accounts = fault
		if status := broken.register(ctx, "north", r, rows); status != 503 || !fault.lost {
			t.Fatal(cut, status)
		}
		denied := s
		denied.current = func() bool { return false }
		if denied.register(ctx, "north", r, rows) != 403 || s.register(ctx, "south", r, rows) != 403 {
			t.Fatal("authority")
		}
		if status := s.register(ctx, "north", r, rows); status != 200 {
			t.Fatal(cut, status)
		}
		got, err := s.accounts.LookupAccounts([]tb.Uint128{rows[0].ID, rows[1].ID, rows[2].ID})
		if err != nil || len(got) != 3 {
			t.Fatal(got, err)
		}
		for j, a := range got {
			want := rows[j]
			want.Timestamp = a.Timestamp
			if a != want || a.Timestamp == 0 {
				t.Fatal("unexpected posting", a)
			}
		}
		if client != nil {
			transfer := tb.Transfer{ID: id(uint64(n + 1)), DebitAccountID: rows[0].ID, CreditAccountID: rows[1].ID, Amount: id(1), Ledger: r.Ledger, Code: 1}
			if _, err = client.CreateTransfers([]tb.Transfer{transfer}); err != nil {
				t.Fatal(err)
			}
			got, err = client.LookupAccounts([]tb.Uint128{rows[0].ID, rows[1].ID})
			if err != nil || len(got) != 2 || got[0].DebitsPosted != id(1) || got[1].CreditsPosted != id(1) {
				t.Fatal("separate funding", got, err)
			}
		}
		if s.register(ctx, "north", r, rows) != 200 {
			t.Fatal("replay")
		}
		other := r
		other.Request = "other"
		if s.register(ctx, "north", other, rows) != 409 {
			t.Fatal("identity reused")
		}
		t.Log("recovered", cut, r.Ledger)
	}
	r, rows, _ := parseRegistration(strings.NewReader(`{"requestId":"race","currency":"CHF"}`), "north", false)
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- s.register(ctx, "north", r, rows) }()
	}
	for range 2 {
		status := <-results
		if status == 503 {
			status = s.register(ctx, "north", r, rows)
		}
		if status != 200 {
			t.Fatal(status)
		}
	}
	// A role change after writing uncertainty leaves the account recoverable.
	entry, custom, ok := parseRegistration(strings.NewReader(fmt.Sprintf(`{"requestId":"race","currency":"CHF","ledger":"%d","address":"asset:cash","type":"asset"}`, r.Ledger)), "north", true)
	if !ok {
		t.Fatal("account input")
	}
	pending := regKey("pending", regKey("intent", "north", "account", entry.Request))
	revoked := s
	revoked.current = func() bool { v, err := s.store.read(ctx, pending); return err == nil && v == "" }
	if status := revoked.register(ctx, "north", entry, custom); status != 403 {
		t.Fatal(status)
	}
	if rows, err := s.accounts.LookupAccounts([]tb.Uint128{custom[0].ID}); err != nil || len(rows) != 0 {
		t.Fatal("revoked creation", rows, err)
	}
	if status := s.register(ctx, "north", entry, custom); status != 200 {
		t.Fatal(status)
	}
	before, err := s.accounts.LookupAccounts([]tb.Uint128{custom[0].ID})
	if err != nil || len(before) != 1 {
		t.Fatal(err)
	}
	expected := custom[0]
	expected.Timestamp = before[0].Timestamp
	if expected != before[0] || expected.Timestamp == 0 {
		t.Fatal("account mismatch", before)
	}
	conflict := entry
	changed := *entry.Account
	changed.Kind = "expense"
	conflict.Account = &changed
	if s.register(ctx, "north", conflict, custom) != 409 {
		t.Fatal("type change")
	}
	if s.register(ctx, "south", entry, custom) != 403 {
		t.Fatal("cross tenant")
	}
	after, err := s.accounts.LookupAccounts([]tb.Uint128{custom[0].ID})
	if err != nil || len(after) != 1 || after[0] != before[0] {
		t.Fatal("refusal changed account")
	}
}

func registrationReplica(t *testing.T) tb.Client {
	const bin = "/app/tigerbeetle"
	file := filepath.Join(t.TempDir(), "registration.tigerbeetle")
	if out, err := exec.Command(bin, "format", "--cluster=7001", "--replica=0", "--replica-count=1", "--development", file).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	cmd := exec.Command(bin, "start", "--addresses=127.0.0.1:0", "--development", file)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	scan := bufio.NewScanner(pipe)
	re := regexp.MustCompile(`cluster=7001: listening on (127\.0\.0\.1:[0-9]+)$`)
	for scan.Scan() {
		if m := re.FindStringSubmatch(scan.Text()); m != nil {
			go func() {
				for scan.Scan() {
				}
			}()
			client, err := tb.NewClient(id(7001), m[1])
			if err != nil {
				t.Fatal(err)
			}
			return client
		}
	}
	t.Fatal("replica unavailable")
	return nil
}
