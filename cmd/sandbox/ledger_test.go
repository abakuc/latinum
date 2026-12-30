package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/abakuc/latinum/approval"
	tb "github.com/tigerbeetle/tigerbeetle-go"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type replica struct {
	tb.Client
	rows   map[tb.Uint128]tb.Transfer
	sent   int
	refuse tb.CreateTransferStatus
	// refuseID, when set, refuses only the batch whose first transfer has this ID.
	refuseID tb.Uint128
}

func (r *replica) LookupTransfers(ids []tb.Uint128) ([]tb.Transfer, error) {
	if row, ok := r.rows[ids[0]]; ok {
		return []tb.Transfer{row}, nil
	}
	return nil, nil
}
func (r *replica) CreateTransfers(rows []tb.Transfer) ([]tb.CreateTransferResult, error) {
	r.sent++
	if r.refuse != 0 && (r.refuseID == tb.Uint128{} || rows[0].ID == r.refuseID) {
		return []tb.CreateTransferResult{{Status: r.refuse}}, nil
	}
	v := rows[0]
	v.Timestamp = 1
	r.rows[v.ID] = v
	return []tb.CreateTransferResult{{Timestamp: 1, Status: tb.TransferCreated}}, nil
}
func TestUnknown(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE sends(id TEXT PRIMARY KEY,payload TEXT,phase TEXT)"); err != nil {
		t.Fatal(err)
	}
	c := &replica{rows: map[tb.Uint128]tb.Transfer{}}
	hold, post := fields("north/gbp", approval.Item{ID: "one", Amount: 6000})
	for _, transfer := range []tb.Transfer{hold, post} {
		w := worker{db: &control{db: db}, client: c, afterSend: func(tb.Transfer) error { return errors.New("lost reply") }}
		if _, err = w.ensure(transfer); err == nil {
			t.Fatal("missing interruption")
		}
		w = worker{db: &control{db: db}, client: c}
		if _, err = w.ensure(transfer); err != nil {
			t.Fatal(err)
		}
		altered := transfer
		altered.Amount = id(7)
		if _, err = w.ensure(altered); err == nil {
			t.Fatal("changed retry accepted")
		}
		c.rows[transfer.ID] = altered
		if _, err = w.ensure(transfer); err == nil {
			t.Fatal("wrong lookup accepted")
		}
		delete(c.rows, transfer.ID)
		if _, err = w.ensure(transfer); err == nil {
			t.Fatal("confirmed row recreated")
		}
	}
	if c.sent != 2 {
		t.Fatal("duplicate send")
	}
}

// A definite ledger refusal is journalled once and never sent again, and the
// release keeps failing closed rather than looking like a lost reply.
func TestRefusedBatch(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE sends(id TEXT PRIMARY KEY,payload TEXT,phase TEXT)"); err != nil {
		t.Fatal(err)
	}
	c := &replica{rows: map[tb.Uint128]tb.Transfer{}, refuse: tb.TransferExceedsCredits}
	hold, _ := fields("north/gbp", approval.Item{ID: "one", Amount: 6000})
	w := worker{db: &control{db: db}, client: c}
	for range 3 {
		if _, err = w.ensure(hold); !errors.Is(err, mismatch) {
			t.Fatal("refusal accepted", err)
		}
	}
	var phase string
	if err = db.QueryRow("SELECT phase FROM sends").Scan(&phase); err != nil || phase != "refused" {
		t.Fatal("refusal not journalled", phase, err)
	}
	if c.sent != 1 || len(c.rows) != 0 {
		t.Fatal("refused batch sent again", c.sent)
	}
}

func TestSnapshotGuard(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE events(scope,version INTEGER); CREATE TABLE snapshots(scope,version INTEGER,body); INSERT INTO events VALUES('north/gbp',1)"); err != nil {
		t.Fatal(err)
	}
	h := ledgerAPI(&control{db: db})
	read := func(scope string, want int) {
		r := httptest.NewRequest("GET", "/ledger", nil)
		r.Header.Set("X-Revision", "1")
		r.Header.Set("X-Scope", scope)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", scope, w.Code, want)
		}
	}
	read("unknown", 403)
	read("north/gbp", 503)
	for _, age := range []int64{7000, 0} {
		s := snapshot{Scope: "north/gbp", Revision: 1, AsOf: time.Now().UnixMilli() - age, Evidence: string(make([]byte, 64))}
		s.Evidence = s.digest()
		b, _ := json.Marshal(s)
		if _, err = db.Exec("DELETE FROM snapshots"); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO snapshots VALUES('north/gbp',1,?)", string(b)); err != nil {
			t.Fatal(err)
		}
		if age > 0 {
			read("north/gbp", 503)
		}
	}
	read("north/gbp", 200)
	read("south/gbp", 503)
	if _, err = db.Exec("INSERT INTO events VALUES('north/gbp',2)"); err != nil {
		t.Fatal(err)
	}
	read("north/gbp", 503)
}

func TestReleaseIntegrity(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("requires Rust Wasm")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	e, err := approval.New(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close(ctx)
	s, _ := approval.Initial("north/gbp")
	apply := func(p string, c approval.Command) {
		s, err = e.Transition(ctx, s, approval.Actor{Person: p, Scope: s.Scope, Generation: s.Generation}, c, 123456, approval.Evidence{Provider: "passkey", Draft: c.Draft, People: []string{"alice", "bob", "carol"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	apply("owner", approval.Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury"})
	apply("owner", approval.Command{Action: "test", Draft: s.Draft.ID})
	apply("deputy", approval.Command{Action: "activate", Draft: s.Draft.ID})
	apply("alice", approval.Command{Action: "submit", ID: "one", Payee: "supplier", Amount: "6000"})
	for _, p := range []string{"bob", "carol"} {
		apply(p, approval.Command{Action: "approve", ID: "one", Seal: s.Items[0].Seal})
	}
	if rows, err := e.Released(ctx, s); err != nil || len(rows) != 1 {
		t.Fatal("valid release refused")
	}
	for _, mutate := range []func(*approval.State){
		func(v *approval.State) { v.Items[0].Votes[1] = "bob" },
		func(v *approval.State) { v.Items[0].Amount++ },
		func(v *approval.State) { v.Outbox = nil },
		func(v *approval.State) { v.Charges[0].Amount-- },
		func(v *approval.State) { v.Scope = "south/gbp" },
	} {
		var v approval.State
		body, _ := json.Marshal(s)
		if err = json.Unmarshal(body, &v); err != nil {
			t.Fatal(err)
		}
		mutate(&v)
		if _, err = e.Released(ctx, v); err == nil {
			t.Fatal("invalid release accepted")
		}
	}
}

func TestCurrencyIsolation(t *testing.T) {
	ledgers := map[uint32]bool{}
	ids := map[tb.Uint128]bool{}
	for _, scope := range []string{"north/gbp", "south/gbp", "north/gbp7", "north/eur7", "north/usd7", "south/gbp7", "south/eur7", "south/usd7"} {
		l := ledger(scope)
		if l == 0 || ledgers[l] {
			t.Fatal("ledger reused", scope)
		}
		ledgers[l] = true
		for _, a := range accounts(l) {
			if a.Ledger != l || ids[a.ID] || a.DebitsPosted != id(0) || a.CreditsPosted != id(0) || a.CreditsPending != id(0) || a.DebitsPending != id(0) {
				t.Fatal("nonzero or reused account", scope)
			}
			ids[a.ID] = true
		}
		hold, post := fields(scope, approval.Item{ID: "same", Amount: 1000})
		if hold.Amount != id(1000) || hold.Ledger != l || post.Ledger != l || hold.ID != post.PendingID {
			t.Fatal(scope)
		}
		for _, key := range []tb.Uint128{hold.ID, post.ID, key(scope, "opening", "seed")} {
			if ids[key] {
				t.Fatal("overlapping IDs", scope)
			}
			ids[key] = true
		}
	}
	if ledger("north/eur") != 0 {
		t.Fatal("ambiguous scale")
	}
}

// Cancel between an accepted create and the mandatory exact lookup. This uses
// the connected job's disposable replica, never a configured ledger endpoint.
func TestShutdownAfterSend(t *testing.T) {
	tools, wasm := os.Getenv("LATINUM_TOOLS"), os.Getenv("LATINUM_WASM")
	if tools == "" || wasm == "" {
		t.Skip("requires connected tools and Wasm")
	}
	t.Setenv("LATINUM_PROFILE", "")
	home := t.TempDir()
	if err := os.Chmod(home, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", filepath.Join(home, "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d, err := approval.Original()
	if err != nil {
		t.Fatal(err)
	}
	state, err := approval.Initial("north/gbp")
	if err != nil {
		t.Fatal(err)
	}
	state.Revision = 1
	directory, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	event, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE directory(id INTEGER, body TEXT); CREATE TABLE events(scope TEXT, version INTEGER, body TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO directory VALUES(1,?)", string(directory)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO events VALUES(?,?,?)", state.Scope, state.Revision, string(event)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	sent := 0
	err = run(ctx, home, filepath.Join(tools, "tigerbeetle"), wasm, func(tb.Transfer) error {
		sent++
		cancel()
		// Give an incorrectly context-bound replica time to exit before lookup.
		time.Sleep(100 * time.Millisecond)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var confirmed int
	if err = db.QueryRow("SELECT count(*) FROM sends WHERE phase='confirmed'").Scan(&confirmed); err != nil {
		t.Fatal(err)
	}
	if sent != 1 || confirmed != 1 {
		t.Fatalf("sends %d, verified %d", sent, confirmed)
	}
}

// Documents current behaviour for the open question in #102: after the ledger
// refuses one release, reconciliation stops at that release. Later releases in
// the same scope are never sent and no snapshot is produced, and repeated
// reconciliation neither resends the refused batch nor reaches the later one.
// specs/refusal/README.md proposes how an operator could close the refusal.
func TestRefusedReleaseBlocksScope(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("requires Rust Wasm")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	e, err := approval.New(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close(ctx)
	s, _ := approval.Initial("north/gbp")
	apply := func(p string, c approval.Command) {
		s, err = e.Transition(ctx, s, approval.Actor{Person: p, Scope: s.Scope, Generation: s.Generation}, c, 123456, approval.Evidence{Provider: "passkey", Draft: c.Draft, People: []string{"alice", "bob", "carol"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	apply("owner", approval.Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury"})
	apply("owner", approval.Command{Action: "test", Draft: s.Draft.ID})
	apply("deputy", approval.Command{Action: "activate", Draft: s.Draft.ID})
	for i, x := range []string{"one", "two"} {
		apply("alice", approval.Command{Action: "submit", ID: x, Payee: "supplier", Amount: "3000"})
		for _, p := range []string{"bob", "carol"} {
			if s.Items[i].Status == "released" {
				break
			}
			apply(p, approval.Command{Action: "approve", ID: x, Seal: s.Items[i].Seal})
		}
	}
	if rows, err := e.Released(ctx, s); err != nil || len(rows) != 2 {
		t.Fatal("releases not admitted", err)
	}
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE sends(id TEXT PRIMARY KEY,payload TEXT,phase TEXT)"); err != nil {
		t.Fatal(err)
	}
	first, _ := fields(s.Scope, s.Items[0])
	second, _ := fields(s.Scope, s.Items[1])
	c := &replica{rows: map[tb.Uint128]tb.Transfer{}, refuse: tb.TransferExceedsCredits, refuseID: first.ID}
	w := worker{db: &control{db: db}, client: c, engine: e}
	for range 3 {
		if _, err = w.reconcile(ctx, s); !errors.Is(err, mismatch) {
			t.Fatal("refused release did not fail closed", err)
		}
	}
	var phase string
	if err = db.QueryRow("SELECT phase FROM sends WHERE id=?", first.ID.BigInt().String()).Scan(&phase); err != nil || phase != "refused" {
		t.Fatal("refusal not journalled", phase, err)
	}
	if _, sent := c.rows[second.ID]; sent {
		t.Fatal("later release settled past a refusal")
	}
	var later int
	if err = db.QueryRow("SELECT count(*) FROM sends WHERE id=?", second.ID.BigInt().String()).Scan(&later); err != nil || later != 0 {
		t.Fatal("later release journalled past a refusal", later, err)
	}
	// One send for the funding seed, one for the refused hold, and nothing after.
	if c.sent != 2 {
		t.Fatal("unexpected sends", c.sent)
	}
}
