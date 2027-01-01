package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/abakuc/latinum/internal/batch"
	"github.com/abakuc/latinum/internal/batch/doubles"
)

// state waits until no check is running and returns what /checks shows.
func state(t *testing.T, s *server) (out struct {
	Running  bool
	Result   string
	Batch    uint64
	LastFull *struct{ Batch uint64 }
}) {
	t.Helper()
	for range 2000 {
		if err := json.Unmarshal([]byte(call(t, s, "viewer", "/checks", "", 200)), &out); err != nil {
			t.Fatal(err)
		}
		if !out.Running {
			return out
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the check did not end")
	return
}

func pay(t *testing.T, s *server, id string, want int) {
	t.Helper()
	code, got := post(s, "operator", "/transfers", fmt.Sprintf(`{"kind":"transfer","ledger":80001,"requestId":%q,"debit":"a","credit":"b","amount":"1"}`, id))
	if code != want {
		t.Fatal(id, code, got)
	}
}

func TestChecks(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	s := batchHost(t, st, db)
	start(t, s)
	for i := range 5 {
		pay(t, s, fmt.Sprint("p", i), 200)
	}
	quick := call(t, s, "viewer", check+"&since=seal", "", 200)
	if !strings.Contains(quick, `"status":"matched since seal 0"`) || !strings.Contains(quick, `"lastFull":null`) {
		t.Fatal(quick)
	}
	full := call(t, s, "viewer", check, "", 200)
	if !strings.Contains(full, `"status":"matched"`) || strings.Contains(full, "lastFull") {
		t.Fatal(full)
	}
	accounts := func(text string) string {
		var v struct{ Accounts json.RawMessage }
		_ = json.Unmarshal([]byte(text), &v)
		return string(v.Accounts)
	}
	if accounts(quick) == "" || accounts(quick) != accounts(full) {
		t.Fatal(quick, full)
	}
	for path, code := range map[string]int{"/checks?from=last": 400, "/checks?ledger=80001": 400} {
		if got, _ := post(s, "admin", path, ""); got != code {
			t.Fatal(path, got)
		}
	}
	call(t, s, "viewer", "/checks?from=first", "", 400)
	call(t, s, "viewer", check+"&since=first", "", 404)
	call(t, s, "viewer", "/accounts?ledger=80001&since=seal", "", 404)
	if code, got := post(s, "operator", "/checks", ""); code != 403 {
		t.Fatal(code, got)
	}
	if code, got := post(s, "admin", "/checks", ""); code != 202 {
		t.Fatal(code, got)
	}
	got := state(t, s)
	if got.Result != "matched" || got.LastFull == nil || got.LastFull.Batch != got.Batch || got.Batch == 0 {
		t.Fatal(got)
	}
	if quick := call(t, s, "viewer", check+"&since=seal", "", 200); strings.Contains(quick, `"lastFull":null`) {
		t.Fatal(quick)
	}
	pay(t, s, "before", 200)
	// Old damage stops payments, and reads go on.
	s.batches.close()
	for k, v := range st.Data {
		if strings.HasPrefix(k, "b1-batch-") && strings.Contains(v, `"p1"`) {
			st.Data[k] = strings.Replace(v, `"amount":"1"`, `"amount":"2"`, 1)
		}
	}
	s = batchHost(t, st, db)
	if code, _ := post(s, "admin", "/checks?from=first", ""); code != 202 {
		t.Fatal(code)
	}
	if got := state(t, s); got.Result != "mismatch" || got.LastFull == nil {
		t.Fatal(got)
	}
	pay(t, s, "after", 503)
	call(t, s, "viewer", "/ledgers", "", 200)
}

// A credential for one ledger learns nothing about the others.
func TestChecksNeedTheWholeCustomer(t *testing.T) {
	s := batchHost(t, doubles.NewStore(), doubles.NewEngine())
	start(t, s)
	for k, g := range s.grants {
		g.Scope = &scope{Ledger: 80001, Asset: "XAU"}
		s.grants[k] = g
	}
	call(t, s, "viewer", "/checks", "", 403)
	if code, _ := post(s, "admin", "/checks", ""); code != 403 {
		t.Fatal(code)
	}
}

func TestChecksRunOnSchedule(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	s := batchHost(t, st, db)
	start(t, s)
	pay(t, s, "p", 200)
	s.batches.close()
	next := &service{store: st, engine: db, every: 20 * time.Millisecond}
	t.Cleanup(next.close)
	c, err := next.customer(t.Context(), s.grants[sha256.Sum256([]byte("viewer"))].Tenant)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := c.Checked(t.Context()); err != nil || m != (batch.Mark{}) {
		t.Fatal("checked at once", m, err)
	}
	for range 2000 {
		if m, err := c.Checked(t.Context()); err == nil && m.Number > 2 && m.Done {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no check ran")
}

// A restart lifts the stop, so the next host must look for the difference at once
// and not only when the next check is due.
func TestRestartFindsTheDifferenceAgain(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	s := batchHost(t, st, db)
	start(t, s)
	for i := range 60 {
		pay(t, s, fmt.Sprint("p", i), 200)
	}
	tenant := s.grants[sha256.Sum256([]byte("viewer"))].Tenant
	// Seal the payment that is changed below, so the sealer never reads it again. It is
	// in the first segment, where a check has no seal to note yet.
	sealer := &batch.Sealer{Tenant: tenant, Store: st, Engine: db, Batches: 40}
	c, err := s.batches.customer(t.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	to, err := c.Point(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.batches.close()
	if err := sealer.Advance(t.Context(), to); err != nil {
		t.Fatal(err)
	}
	// A finished check first, so the next one is not due for a day.
	s = batchHost(t, st, db)
	post(s, "admin", "/checks", "")
	if got := state(t, s); got.Result != "matched" {
		t.Fatal(got)
	}
	for k, v := range st.Data {
		if strings.HasPrefix(k, "b1-batch-") && strings.Contains(v, `"p1"`) {
			st.Data[k] = strings.Replace(v, `"amount":"1"`, `"amount":"2"`, 1)
		}
	}
	post(s, "admin", "/checks", "")
	if got := state(t, s); got.Result != "mismatch" {
		t.Fatal(got)
	}
	s.batches.close()
	s = batchHost(t, st, db)
	s.batches.every = 24 * time.Hour
	call(t, s, "viewer", "/ledgers", "", 200)
	for range 2000 {
		if code, _ := post(s, "operator", "/transfers", `{"kind":"transfer","ledger":80001,"requestId":"again","debit":"a","credit":"b","amount":"1"}`); code == 503 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("payments went on after a restart")
}
