package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/internal/book"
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
	accounts []tb.Account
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
	if _, err = db.Exec("CREATE TABLE sends(id TEXT PRIMARY KEY,payload TEXT,phase TEXT); CREATE TABLE refusals(id TEXT PRIMARY KEY,codes TEXT NOT NULL)"); err != nil {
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

// LookupAccounts derives posted balances from the stored transfers. Holds are
// posted by their post-pending transfer, so nothing stays pending.
func (r *replica) LookupAccounts(ids []tb.Uint128) ([]tb.Account, error) {
	debits, credits := map[tb.Uint128]uint64{}, map[tb.Uint128]uint64{}
	for _, t := range r.rows {
		if (tb.TransferFlags{Pending: true}).ToUint16()&t.Flags != 0 {
			continue
		}
		n := t.Amount.BigInt().Uint64()
		debits[t.DebitAccountID] += n
		credits[t.CreditAccountID] += n
	}
	var out []tb.Account
	for _, want := range ids {
		for _, a := range r.accounts {
			if a.ID == want {
				a.Timestamp = 1
				a.DebitsPosted, a.CreditsPosted = id(debits[want]), id(credits[want])
				out = append(out, a)
			}
		}
	}
	return out, nil
}

// refusalScope releases "one" and "two" in north/gbp, then has the ledger refuse
// the hold of "one" with exceeds_credits. It returns the worker, the replica and
// the approved state, stored as the scope's latest event.
func refusalScope(t *testing.T) (*worker, *replica, approval.State, *sql.DB) {
	t.Helper()
	e, s := releasedPair(t)
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec("CREATE TABLE sends(id TEXT PRIMARY KEY,payload TEXT,phase TEXT); CREATE TABLE refusals(id TEXT PRIMARY KEY,codes TEXT NOT NULL); CREATE TABLE events(scope TEXT, version INTEGER, body TEXT)"); err != nil {
		t.Fatal(err)
	}
	first, _ := fields(s.Scope, s.Items[0])
	_, rows, err := chart(s.Scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &replica{rows: map[tb.Uint128]tb.Transfer{}, refuse: tb.TransferExceedsCredits, refuseID: first.ID, accounts: rows}
	w := &worker{db: &control{db: db}, client: c, engine: e}
	store(t, db, s)
	return w, c, s, db
}

// releasedPair approves and releases "one" and "two", 3000 each, in north/gbp.
func releasedPair(t *testing.T) (*approval.Engine, approval.State) {
	t.Helper()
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
	t.Cleanup(func() { e.Close(ctx) })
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
	return e, s
}

func store(t *testing.T, db *sql.DB, s approval.State) {
	t.Helper()
	body, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO events VALUES(?,?,?)", s.Scope, s.Revision, string(body)); err != nil {
		t.Fatal(err)
	}
}

// close asks the sender for its host facts and has an administrator close "one".
func closeRefusal(t *testing.T, w *worker, s approval.State) (approval.State, approval.Refusal) {
	t.Helper()
	facts, err := w.facts(context.Background(), s.Scope, s.Revision, "one")
	if err != nil {
		t.Fatal(err)
	}
	next, err := w.engine.Transition(context.Background(), s, approval.Actor{Person: "owner", Scope: s.Scope, Generation: s.Generation}, approval.Command{Action: "close", ID: "one", Seal: s.Items[0].Seal}, 123457, approval.Evidence{Refusal: &facts})
	if err != nil {
		t.Fatal("close refused", err, facts)
	}
	return next, facts
}

// #102 before and after: a refused release blocks its scope until an
// administrator closes it. Then the later release settles and the snapshot
// balances, with the refused release contributing zero.
func TestRefusedReleaseBlocksScope(t *testing.T) {
	ctx := context.Background()
	w, c, s, db := refusalScope(t)
	first, _ := fields(s.Scope, s.Items[0])
	second, _ := fields(s.Scope, s.Items[1])
	// Before closure: reconciliation stops at the refusal, and repeated runs
	// neither resend the refused batch nor reach the later release.
	for range 3 {
		if _, err := w.reconcile(ctx, s); !errors.Is(err, mismatch) {
			t.Fatal("refused release did not fail closed", err)
		}
	}
	var phase, codes string
	if err := db.QueryRow("SELECT s.phase, r.codes FROM sends s JOIN refusals r ON r.id=s.id WHERE s.id=?", first.ID.BigInt().String()).Scan(&phase, &codes); err != nil || phase != "refused" || codes != "exceeds_credits" {
		t.Fatal("refusal not journalled", phase, codes, err)
	}
	if _, sent := c.rows[second.ID]; sent {
		t.Fatal("later release settled past a refusal")
	}
	var later int
	if err := db.QueryRow("SELECT count(*) FROM sends WHERE id=?", second.ID.BigInt().String()).Scan(&later); err != nil || later != 0 {
		t.Fatal("later release journalled past a refusal", later, err)
	}
	// One send for the funding seed, one for the refused hold, and nothing after.
	if c.sent != 2 {
		t.Fatal("unexpected sends", c.sent)
	}

	// After closure: the second release settles and nothing is sent for the first.
	closed, facts := closeRefusal(t, w, s)
	if !facts.Journal || !facts.Definite || !facts.Absent || len(facts.Codes) != 1 || facts.Codes[0] != "exceeds_credits" {
		t.Fatal("host facts", facts)
	}
	snap, err := w.reconcile(ctx, closed)
	if err != nil {
		t.Fatal("closed refusal still blocks the scope", err)
	}
	if _, sent := c.rows[first.ID]; sent {
		t.Fatal("closed refusal was sent")
	}
	if _, ok := c.rows[second.ID]; !ok || c.sent != 4 {
		t.Fatal("later release did not settle", c.sent)
	}
	if len(snap.History) != 2 || snap.History[0].Status != "refused" || snap.History[0].Reservation != "" || snap.History[0].Settlement != "" || len(snap.History[0].Legs) != 0 || snap.History[1].Status != "" {
		t.Fatal("history", snap.History)
	}
	if snap.Debits != snap.Credits || snap.Received != "3000" {
		t.Fatal("snapshot does not balance with the refusal at zero", snap.Debits, snap.Credits, snap.Received)
	}
	if again, err := w.reconcile(ctx, closed); err != nil || again.Evidence != snap.Evidence || c.sent != 4 {
		t.Fatal("reconciliation not repeatable", err)
	}
}

// Recheck: an ID of a closed refusal that later appears fails reconciliation
// closed as a discrepancy.
func TestClosedRefusalAppears(t *testing.T) {
	ctx := context.Background()
	w, c, s, _ := refusalScope(t)
	if _, err := w.reconcile(ctx, s); !errors.Is(err, mismatch) {
		t.Fatal(err)
	}
	closed, _ := closeRefusal(t, w, s)
	if _, err := w.reconcile(ctx, closed); err != nil {
		t.Fatal(err)
	}
	for _, leg := range []func() tb.Transfer{
		func() tb.Transfer { h, _ := fields(s.Scope, s.Items[0]); return h },
		func() tb.Transfer { _, p := fields(s.Scope, s.Items[0]); return p },
	} {
		injected := leg()
		c.rows[injected.ID] = injected
		if _, err := w.reconcile(ctx, closed); !errors.Is(err, mismatch) {
			t.Fatal("injected transfer of a closed refusal accepted", err)
		}
		delete(c.rows, injected.ID)
	}
}

// The host reports each fact the desk needs, and the desk refuses a close
// whenever a fact is missing.
func TestRefusalFacts(t *testing.T) {
	ctx := context.Background()
	w, c, s, db := refusalScope(t)
	first, post := fields(s.Scope, s.Items[0])
	token := first.ID.BigInt().String()
	// Never journalled: no definite refusal yet.
	facts, err := w.facts(ctx, s.Scope, s.Revision, "one")
	if err != nil || !facts.Journal || facts.Definite || !facts.Absent || len(facts.Codes) != 0 {
		t.Fatal("unjournalled", facts, err)
	}
	if _, err := w.facts(ctx, s.Scope, s.Revision-1, "one"); err == nil {
		t.Fatal("stale revision answered")
	}
	if _, err := w.facts(ctx, s.Scope, s.Revision, "missing"); err == nil {
		t.Fatal("unknown release answered")
	}
	// Uncertain journal entry: unknown is not a refusal.
	if _, err = db.Exec("INSERT INTO sends VALUES(?,?,'unknown')", token, "x"); err != nil {
		t.Fatal(err)
	}
	if facts, _ = w.facts(ctx, s.Scope, s.Revision, "one"); facts.Journal {
		t.Fatal("unknown phase reported as refusal")
	}
	if _, err = db.Exec("UPDATE sends SET phase='confirmed'"); err != nil {
		t.Fatal(err)
	}
	if facts, _ = w.facts(ctx, s.Scope, s.Revision, "one"); facts.Journal {
		t.Fatal("confirmed phase reported as refusal")
	}
	if _, err = db.Exec("DELETE FROM sends"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.reconcile(ctx, s); !errors.Is(err, mismatch) {
		t.Fatal(err)
	}
	// Decision 5: a refused post after a successful hold is out of scope. The
	// hold is confirmed, so the journal fact fails and the release stays closed.
	held := s
	if _, err = db.Exec("UPDATE sends SET phase='confirmed' WHERE id=?", token); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO sends VALUES(?,?,'refused')", post.ID.BigInt().String(), "y"); err != nil {
		t.Fatal(err)
	}
	if facts, _ = w.facts(ctx, held.Scope, held.Revision, "one"); facts.Journal {
		t.Fatal("refused post after a hold reported as closable")
	}
	if _, err = db.Exec("UPDATE sends SET phase='refused' WHERE id=?", token); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("DELETE FROM sends WHERE id=?", post.ID.BigInt().String()); err != nil {
		t.Fatal(err)
	}
	// Present in the ledger: not absent, and the desk refuses the close.
	c.rows[first.ID] = first
	facts, err = w.facts(ctx, s.Scope, s.Revision, "one")
	if err != nil || facts.Absent || !facts.Journal || !facts.Definite {
		t.Fatal("present transfer reported absent", facts, err)
	}
	if _, err := w.engine.Transition(ctx, s, approval.Actor{Person: "owner", Scope: s.Scope, Generation: s.Generation}, approval.Command{Action: "close", ID: "one", Seal: s.Items[0].Seal}, 123457, approval.Evidence{Refusal: &facts}); err == nil {
		t.Fatal("closed while a transfer exists")
	}
	delete(c.rows, first.ID)
}

// A refund released before its original was closed is never sent. It blocks
// reconciliation until it is closed in the same way, with no refusal of its own.
func TestClosedOriginalRefund(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("requires Rust Wasm")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	d, err := approval.Original()
	if err != nil {
		t.Fatal(err)
	}
	d.Workspaces[0].Scope = "north/gbp7"
	e, err := approval.NewWithDirectory(ctx, b, d)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close(ctx)
	s, _ := approval.Initial("north/gbp7")
	now := int64(123456)
	apply := func(p string, c approval.Command, proof approval.Evidence) {
		t.Helper()
		now++
		s, err = e.Transition(ctx, s, approval.Actor{Person: p, Scope: s.Scope, Generation: s.Generation}, c, now, proof)
		if err != nil {
			t.Fatal(c.Action, c.ID, err)
		}
	}
	setup := approval.Evidence{Provider: "passkey", People: []string{"alice", "bob", "carol"}}
	apply("owner", approval.Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury"}, approval.Evidence{})
	setup.Draft = s.Draft.ID
	apply("owner", approval.Command{Action: "test", Draft: s.Draft.ID}, setup)
	apply("deputy", approval.Command{Action: "activate", Draft: s.Draft.ID}, approval.Evidence{})
	for i, r := range []book.Request{
		{Template: "payment", Reference: "sale-ref", Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "500"}}},
		{Template: "refund", Reference: "back-ref", Original: "sale", Postings: []book.Posting{{Debit: "beneficiary", Credit: "escrow", Amount: "200"}}},
	} {
		c := approval.Command{ID: []string{"sale", "back"}[i], Action: "submit", Request: &r}
		preview, err := e.Preview(ctx, s, approval.Actor{Person: "alice", Scope: s.Scope, Generation: s.Generation}, c, now)
		if err != nil {
			t.Fatal(err)
		}
		c.PreviewDigest = preview.Digest
		apply("alice", c, approval.Evidence{})
		apply("bob", approval.Command{Action: "approve", ID: c.ID, Seal: s.Items[i].Seal}, approval.Evidence{})
	}
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE sends(id TEXT PRIMARY KEY,payload TEXT,phase TEXT); CREATE TABLE refusals(id TEXT PRIMARY KEY,codes TEXT NOT NULL); CREATE TABLE events(scope TEXT, version INTEGER, body TEXT)"); err != nil {
		t.Fatal(err)
	}
	saleHolds, _ := batches(s.Scope, s.Items[0])
	backHolds, backPosts := batches(s.Scope, s.Items[1])
	_, rows, _ := chart(s.Scope, nil)
	c := &replica{rows: map[tb.Uint128]tb.Transfer{}, refuse: tb.TransferExceedsCredits, refuseID: saleHolds[0].ID, accounts: rows}
	w := &worker{db: &control{db: db}, client: c, engine: e}
	if _, err = w.reconcile(ctx, s); !errors.Is(err, mismatch) {
		t.Fatal(err)
	}
	store(t, db, s)
	facts, err := w.facts(ctx, s.Scope, s.Revision, "sale")
	if err != nil {
		t.Fatal(err)
	}
	apply("owner", approval.Command{Action: "close", ID: "sale", Seal: s.Items[0].Seal}, approval.Evidence{Refusal: &facts})
	for range 2 {
		if _, err = w.reconcile(ctx, s); !errors.Is(err, mismatch) {
			t.Fatal("refund of a closed original passed reconciliation", err)
		}
	}
	journalled := func(batch []tb.Transfer) bool {
		var n int
		_ = db.QueryRow("SELECT count(*) FROM sends WHERE id=?", batch[0].ID.BigInt().String()).Scan(&n)
		return n != 0
	}
	if journalled(backHolds) || journalled(backPosts) || c.rows[backHolds[0].ID].ID != (tb.Uint128{}) {
		t.Fatal("refund of a closed original was sent")
	}
	store(t, db, s)
	facts, err = w.facts(ctx, s.Scope, s.Revision, "back")
	if err != nil || !facts.Journal || facts.Definite || !facts.Absent {
		t.Fatal("dependant facts", facts, err)
	}
	apply("deputy", approval.Command{Action: "close", ID: "back", Seal: s.Items[1].Seal}, approval.Evidence{Refusal: &facts})
	snap, err := w.reconcile(ctx, s)
	if err != nil || len(snap.History) != 2 || snap.History[0].Status != "refused" || snap.History[1].Status != "refused" || snap.Received != "0" {
		t.Fatal("closed original and refund", err, snap.History)
	}
}
