package batch

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abakuc/latinum/internal/batch/doubles"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// traffic fills several small segments on two ledgers. Holds stay open across
// seals, and some are captured or cancelled much later.
func traffic(t *testing.T, w *Writer, rounds int) {
	t.Helper()
	first, second := book, book+1
	book = second
	for _, i := range []Instruction{ask("ledger", "L2"), ask("account", "B1", "issuer", "debit"), ask("account", "B2", "alice", "credit")} {
		want(t, w, []Instruction{i}, Done)
	}
	other := ask("transfer", "other", "issuer", "alice", "7")
	book = first
	want(t, w, []Instruction{ask("transfer", "0", "issuer", "alice", "1000"), other, ask("reserve", "long", "alice", "bob", "9")}, "ok ok ok")
	for i := range rounds {
		id := func(s string) string { return fmt.Sprint(s, i) }
		want(t, w, []Instruction{
			ask("transfer", id("a"), "alice", "bob", "3"), ask("reserve", id("h"), "alice", "bob", "5"), ask("transfer", id("n"), "bob", "alice", "99999"),
			ask("linked", id("l"), "alice", "bob", "1", "issuer", "alice", "2"),
		}, "ok ok refused ok")
		if i == 4 {
			// A refused ID again, and with other terms.
			want(t, w, []Instruction{ask("transfer", "n1", "bob", "alice", "99999"), ask("transfer", "n2", "bob", "alice", "1")}, "refused conflict")
		}
		if i == 5 {
			want(t, w, []Instruction{ask("account", "late", "carol", "credit")}, Done)
		}
		if i >= 3 {
			old := fmt.Sprint("h", i-3)
			e := []Instruction{ask("post", id("r"), old), ask("partial", id("r"), old, "2"), ask("void", id("r"), old)}[i%3]
			want(t, w, []Instruction{e}, Done)
		}
	}
	want(t, w, []Instruction{ask("post", "end", "long")}, Done)
}

func small(tenant string, st Store, db Books) *Sealer {
	return &Sealer{Tenant: tenant, Store: st, Engine: db, Instructions: 12, Batches: 5, Pause: time.Millisecond}
}

// sealed runs on the double and on the real engine and stores.
func sealed(t *testing.T, db both, shelves func() Store) {
	book++
	defer func() { book++ }() // Its second ledger is taken too.
	st := shelves()
	w := opening(t, "sealed", st, db)
	traffic(t, w, 12)
	// One batch at a time, with a new host each time.
	for n := uint64(1); n <= w.number; n++ {
		if err := small("sealed", st, db).Advance(ctx, n); err != nil {
			t.Fatal(n, err)
		}
	}
	s := small("sealed", st, db)
	if err := s.Advance(ctx, w.number); err != nil {
		t.Fatal(err)
	}
	if s.sealed < 4 || s.checked != w.number {
		t.Fatal(s.sealed, s.checked, w.number)
	}
	next, previous, total := uint64(1), "", uint64(0)
	for n := uint64(1); n <= s.sealed; n++ {
		text, err := st.Get(ctx, s.sealKey(n))
		var c seal
		if err != nil || json.Unmarshal([]byte(text), &c) != nil || c.First != next || c.Previous != previous || c.Instructions == 0 {
			t.Fatal(n, err, text)
		}
		next, previous, total = c.Last+1, digest(text), total+c.Instructions
	}
	t.Log(s.sealed, "seals over", total, "instructions")
	// What a new host loads and continues is what a comparison from the start finds.
	for _, id := range []uint32{book, book + 1} {
		expected, err := (View{"sealed", st, db}).Reconcile(ctx, id, w.number)
		if err != nil {
			t.Fatal(err)
		}
		var got []Totals
		for _, a := range s.books.accounts {
			if a.Ledger == id {
				got = append(got, Totals{a.entry.Account, a.entry.Normal, a.dp.String(), a.cp.String(), a.dr.String(), a.cr.String()})
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(expected) {
			t.Fatal(got, expected)
		}
	}
	// Customers cannot reach the seals.
	e := ask("transfer", "seal", "issuer", "alice", "1")
	e.Ledger = SealLedger
	want(t, w, []Instruction{e}, Invalid)
	// More payments do not disturb a finished seal.
	want(t, w, []Instruction{ask("transfer", "more", "issuer", "alice", "1")}, Done)
	if err := small("sealed", st, db).Advance(ctx, w.number); err != nil {
		t.Fatal(err)
	}
}

// ended is a journal with several segments, on doubles whose clock is fixed so
// that two runs give the same bytes.
func ended(t *testing.T) (*doubles.Store, *doubles.Engine, *Writer) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	db.Clock = uint64(time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC).UnixNano())
	w := opening(t, "t", st, db)
	traffic(t, w, 8)
	return st, db, w
}

// TestSealFailures loses each call of the sealing in turn. A new host finishes
// it, and every record must be as if nothing had happened.
func TestSealFailures(t *testing.T) {
	run := func(f *doubles.Fault) (map[string]string, []tb.Uint128, error) {
		st, db, w := ended(t)
		st.Fault, db.Fault = f, f
		err := small("t", st, db).Advance(ctx, w.number)
		if err != nil && err != ErrUnknown {
			t.Fatal(f.At, f.After, err)
		}
		st.Fault, db.Fault = nil, nil
		if again := small("t", st, db).Advance(ctx, w.number); again != nil {
			t.Fatal(f.At, f.After, again)
		}
		return st.Data, db.Order, err
	}
	f := &doubles.Fault{}
	data, order, err := run(f)
	if err != nil {
		t.Fatal(err)
	}
	for at := 1; at <= f.Calls; at++ {
		for _, after := range []bool{false, true} {
			got, sent, err := run(&doubles.Fault{At: at, After: after})
			if err == nil || !maps.Equal(got, data) || !slices.Equal(sent, order) {
				t.Fatal(at, after, err, len(got), len(data), len(sent), len(order))
			}
		}
	}
	t.Log("lost each of", f.Calls, "calls, before and after")
}

// TestSealMismatch changes one thing. Nothing may be sealed after it.
func TestSealMismatch(t *testing.T) {
	stray := func(db *doubles.Engine, ledger uint32) {
		x := tb.Transfer{ID: tb.ToUint128(99), Ledger: ledger, Code: 1, Amount: tb.ToUint128(1), UserData32: 900,
			DebitAccountID: accountID("t", ledger, "issuer"), CreditAccountID: accountID("t", ledger, "alice")}
		if db.One(x) != tb.TransferCreated {
			t.Fatal("no stray transfer")
		}
	}
	edit := func(st *doubles.Store, k, a, b string) {
		if !strings.Contains(st.Data[k], a) {
			t.Fatal("nothing to change", a)
		}
		st.Data[k] = strings.Replace(st.Data[k], a, b, 1)
	}
	type change = func(*doubles.Store, *doubles.Engine, *Writer, *Sealer)
	root := func(st *doubles.Store, s *Sealer, pick func(seal) tree) string {
		var c seal
		_ = json.Unmarshal([]byte(st.Data[s.sealKey(s.sealed)]), &c)
		return s.pageKey(pick(c).Root)
	}
	// Before sealing starts.
	for name, do := range map[string]change{
		"a changed batch": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ *Sealer) {
			edit(st, w.batchKey(9), `"3"`, `"4"`)
		},
		"a lost batch": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ *Sealer) { delete(st.Data, w.batchKey(9)) },
		"a changed result": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ *Sealer) {
			edit(st, w.resultKey(9), "exceeds_credits", "exceeds_debits")
		},
		"a lost refusal": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ *Sealer) { delete(st.Data, w.refusalKey("n1")) },
		"a refusal with other terms": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ *Sealer) {
			edit(st, w.refusalKey("n1"), `"99999"`, `"99998"`)
		},
		"a lost result": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ *Sealer) { delete(st.Data, w.resultKey(9)) },
		"a transfer missing from the engine": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, _ *Sealer) {
			db.Order = slices.Delete(db.Order, 2, 3)
		},
		"another total": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, _ *Sealer) {
			for i := range db.History[accountID("t", book, "bob")] {
				db.History[accountID("t", book, "bob")][i].CreditsPosted = tb.ToUint128(1)
			}
		},
		"an account only in the engine": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, _ *Sealer) {
			id := tb.ToUint128(98)
			db.Accounts[id] = &tb.Account{ID: id, Ledger: book, Code: 1, Timestamp: db.Transfers[db.Order[0]].Timestamp}
		},
		"another kind of account": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, _ *Sealer) {
			db.Accounts[accountID("t", book, "bob")].Flags = 0
		},
	} {
		st, db, w := ended(t)
		do(st, db, w, nil)
		s := small("t", st, db)
		if err := s.Advance(ctx, w.number); err != ErrMismatch {
			t.Errorf("%s: %v", name, err)
		}
		if found := seals(st, db, s); found > 3 {
			t.Errorf("%s: %d seals", name, found)
		}
	}
	// After some segments were sealed. Most are noticed by the next host.
	for name, do := range map[string]change{
		"a changed seal": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, s *Sealer) {
			edit(st, s.sealKey(s.sealed), `"refusals":`, `"refusals":1`)
		},
		"a lost seal": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, s *Sealer) { delete(st.Data, s.sealKey(s.sealed)) },
		"a changed page of accounts": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, s *Sealer) {
			edit(st, root(st, s, func(c seal) tree { return c.Accounts }), `"v":"`, `"v":"1`)
		},
		"a lost page of accounts": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, s *Sealer) {
			delete(st.Data, root(st, s, func(c seal) tree { return c.Accounts }))
		},
		"a changed page of holds": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, s *Sealer) {
			edit(st, root(st, s, func(c seal) tree { return c.Holds }), `"a":"`, `"a":"1`)
		},
		"half a seal in the engine": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, s *Sealer) {
			delete(db.Transfers, engineID("seal", "t", s.sealed, 1))
		},
		"another seal stored for the next": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, s *Sealer) {
			st.Data[s.sealKey(s.sealed+1)] = "{}"
		},
		"another seal sent for the next": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, s *Sealer) {
			rows := sealTransfers("t", s.sealed+1, digest("x"))
			_, _ = db.CreateTransfers(rows[:])
		},
		"a transfer between two segments": func(_ *doubles.Store, db *doubles.Engine, w *Writer, _ *Sealer) {
			stray(db, book+1)
			want(t, w, []Instruction{ask("transfer", "z", "issuer", "alice", "1")}, Done)
		},
	} {
		st, db, w := ended(t)
		half := w.number - 9
		s := small("t", st, db)
		if err := s.Advance(ctx, half); err != nil || s.sealed < 2 {
			t.Fatal(err, s.sealed)
		}
		before := s.sealed
		do(st, db, w, s)
		next := small("t", st, db)
		// What the last seal names is checked at once, not only when it is used.
		if strings.Contains(name, " page of ") || strings.HasSuffix(name, "ed seal") || strings.HasPrefix(name, "a lost") {
			if err := next.Open(ctx); err != ErrMismatch {
				t.Errorf("%s was not found at the start: %v", name, err)
			}
		}
		for i := range 6 {
			want(t, w, []Instruction{ask("transfer", fmt.Sprint("y", i), "issuer", "alice", "1")}, Done)
		}
		if err := next.Advance(ctx, w.number); err != ErrMismatch {
			t.Errorf("%s: %v", name, err)
		}
		if found := seals(st, db, s); found > before+3 {
			t.Errorf("%s: %d seals after %d", name, found, before)
		}
	}
}

// Two hosts that disagree about one seal cannot both succeed.
func TestSecondSealIsRefused(t *testing.T) {
	s := small("t", doubles.NewStore(), doubles.NewEngine())
	if err := s.witness(1, digest("x")); err != nil {
		t.Fatal(err)
	}
	if err := s.witness(1, digest("x")); err != nil {
		t.Fatal("the same seal again", err)
	}
	if err := s.witness(1, digest("y")); err != ErrMismatch {
		t.Fatal(err)
	}
}

// seals counts the complete seals.
func seals(st *doubles.Store, db *doubles.Engine, s *Sealer) (n uint64) {
	for {
		rows, err := s.witnessed(n + 1)
		if err != nil || !carries(rows, s.Tenant, n+1, digest(st.Data[s.sealKey(n+1)])) {
			return n
		}
		n++
	}
}

// An unfinished batch is never part of a seal.
func TestUnfinishedBatchIsNotSealed(t *testing.T) {
	st, db, w := ended(t)
	delete(st.Data, w.resultKey(w.number))
	s := small("t", st, db)
	s.Batches = w.number
	s.Instructions = 1 << 40
	if err := s.Advance(ctx, w.number); err == nil || seals(st, db, s) != 0 {
		t.Fatal(err)
	}
}

func TestTree(t *testing.T) {
	st := doubles.NewStore()
	rows := make([]ledgerRow, 260_000)
	for i := range rows {
		rows[i] = ledgerRow(i + 1)
	}
	for _, n := range []int{0, 1, pageRows, pageRows + 1, pageRows * pageRows, pageRows*pageRows + 1} {
		s := &Sealer{Tenant: "t", Store: st, pages: map[string]bool{}}
		got, err := plant(ctx, s, map[string]bool{}, rows[:n])
		if err != nil {
			t.Fatal(err)
		}
		at := 0
		if err := each(ctx, s, got, func(r ledgerRow) bool { at++; return r == rows[at-1] }); err != nil || at != n {
			t.Fatal(n, at, err)
		}
		// Only the changed page and the ones above it are written again.
		if n > 1 {
			changed := slices.Clone(rows[:n])
			changed[n-1] = 9_999_999
			puts, levels := st.Puts, 1
			for k := n; k > pageRows; k = (k + pageRows - 1) / pageRows {
				levels++
			}
			if _, err := plant(ctx, s, map[string]bool{}, changed); err != nil || st.Puts-puts != levels {
				t.Fatal(n, st.Puts-puts, levels, err)
			}
		}
		if got.Count--; n > 0 && each(ctx, s, got, func(ledgerRow) bool { return true }) == nil {
			t.Fatal("a wrong count was accepted")
		}
	}
	// The longest names and totals still fit one record.
	long, most := strings.Repeat("n", 64), new(big.Int).Lsh(big.NewInt(1), 127).String()
	a := accountRow{1<<32 - 1, long, "credit", long, MaxBatches, 1 << 63, strings.Join([]string{most, most, most, most}, " ")}
	h := holdRow{1<<32 - 1, long, long, long, maxAmount.String(), MaxBatches, 1 << 63}
	for _, v := range []any{slices.Repeat([]accountRow{a}, pageRows), slices.Repeat([]holdRow{h}, pageRows)} {
		raw, _ := json.Marshal(v)
		if len(raw) > MaxBytes {
			t.Fatal(len(raw))
		}
		t.Log("largest page", len(raw))
	}
}

// TestSealWhilePaying seals in the background, and again with a new host.
func TestSealWhilePaying(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	opening(t, "t", st, db)
	pay := func(name string, n int) {
		s := small("t", st, db)
		s.Stopped = func(err error) { t.Error("stopped", err) }
		q := NewQueue(&Writer{Tenant: "t", Store: st, Engine: db}, s)
		defer q.Close()
		var payers sync.WaitGroup
		for p := range 4 {
			payers.Go(func() {
				for i := range n {
					if a := q.One(ctx, ask("transfer", fmt.Sprint(name, p, "-", i), "issuer", "alice", "1"), nil); a.Outcome != Done {
						t.Error(a)
					}
				}
			})
		}
		payers.Wait()
		eventually(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.done == s.written })
	}
	pay("a", 200)
	first := seals(st, db, small("t", st, db))
	pay("b", 50)
	if last := seals(st, db, small("t", st, db)); first < 10 || last <= first {
		t.Fatal(first, last)
	} else {
		t.Log(first, "seals, then", last)
	}
	// A new host that finds everything compared must not wait.
	s := small("t", st, db)
	w := &Writer{Tenant: "t", Store: st, Engine: db}
	if err := w.Open(ctx); err != nil {
		t.Fatal(err)
	}
	s.Batches = 1
	if err := s.Advance(ctx, w.number); err != nil || s.sealed == 0 || s.first != w.number+1 {
		t.Fatal(err, s.first, w.number)
	}
	idle := small("t", st, db)
	idle.Batches = 1
	q := NewQueue(&Writer{Tenant: "t", Store: st, Engine: db}, idle)
	defer q.Close()
	for i := range 20 {
		short, stop := context.WithTimeout(ctx, 10*time.Second)
		// The first is a repeat, which writes no batch.
		id := fmt.Sprint("c", i)
		if i == 0 {
			id = "a0-0"
		}
		if a := q.One(short, ask("transfer", id, "issuer", "alice", "1"), nil); a.Outcome != Done {
			t.Fatal(i, a)
		}
		stop()
	}
}

func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited too long")
		}
	}
}

// slowStore holds every read of the sealer until it is let go.
type slowStore struct {
	Store
	gate chan struct{}
}

func (s slowStore) Get(c context.Context, k string) (string, error) {
	select {
	case <-s.gate:
	case <-c.Done():
		return "", c.Err()
	}
	return s.Store.Get(c, k)
}

// Payments wait when three segments are unchecked, and go on afterwards.
func TestPaymentsWaitForChecks(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	opening(t, "t", st, db)
	slow := slowStore{st, make(chan struct{})}
	q := NewQueue(&Writer{Tenant: "t", Store: st, Engine: db}, small("t", slow, db))
	defer q.Close()
	paid := 0
	for ; paid < 100; paid++ {
		short, stop := context.WithTimeout(ctx, 200*time.Millisecond)
		a := q.One(short, ask("transfer", fmt.Sprint(paid), "issuer", "alice", "1"), nil)
		stop()
		if a.Outcome != Done {
			break
		}
	}
	if paid < 5 || paid > 15 {
		t.Fatal("paid before waiting:", paid)
	}
	close(slow.gate)
	// The one that waited was not sent, so it is new.
	if a := q.One(ctx, ask("transfer", fmt.Sprint(paid), "issuer", "alice", "1"), nil); a.Outcome != Done {
		t.Fatal(a)
	}
}

// A mismatch stops this customer only, and reads go on.
func TestMismatchStopsPayments(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	opening(t, "t", st, db)
	told := make(chan error, 2)
	s := small("t", st, db)
	s.Stopped = func(err error) { told <- err }
	q := NewQueue(&Writer{Tenant: "t", Store: st, Engine: db}, s)
	defer q.Close()
	pay := func(i int) string {
		return q.One(ctx, ask("transfer", fmt.Sprint(i), "issuer", "alice", "1"), nil).Outcome
	}
	if pay(0) != Done {
		t.Fatal("not paid")
	}
	db.One(tb.Transfer{ID: tb.ToUint128(99), Ledger: book, Code: 1, Amount: tb.ToUint128(1), DebitAccountID: accountID("t", book, "issuer"), CreditAccountID: accountID("t", book, "alice")})
	for i := 1; i < 200; i++ {
		if pay(i) == Unknown {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := <-told; err != ErrMismatch {
		t.Fatal(err)
	}
	if pay(1000) != Unknown {
		t.Fatal("a stopped customer paid")
	}
	kept := book
	defer func() { book = kept }()
	book += 50
	w := opening(t, "other", st, db)
	want(t, w, []Instruction{ask("transfer", "1", "issuer", "alice", "1")}, Done)
}
