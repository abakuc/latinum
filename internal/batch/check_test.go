package batch

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/abakuc/latinum/internal/batch/doubles"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// checked runs on the double and on the real engine and stores.
func checked(t *testing.T, db both, shelves func() Store) {
	book++
	defer func() { book++ }()
	st := shelves()
	w := opening(t, "checked", st, db)
	traffic(t, w, 12)
	v := View{"checked", st, db}
	seal := func(to uint64) uint64 {
		s := small("checked", st, db)
		if err := s.Advance(ctx, to); err != nil {
			t.Fatal(err)
		}
		return s.sealed
	}
	same := func(to, seal uint64) {
		t.Helper()
		for _, id := range []uint32{book, book + 1} {
			want, err := v.Reconcile(ctx, id, to)
			if err != nil {
				t.Fatal(err)
			}
			got, since, err := v.Quick(ctx, id, to)
			if err != nil || since != seal || fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatal(to, since, seal, err, got, want)
			}
		}
	}
	same(w.number, 0)
	n := seal(w.number - 4)
	if n < 3 {
		t.Fatal(n)
	}
	same(w.number, n)
	// A batch before the newest seal needs an older one.
	var first sealText
	text, _ := st.Get(ctx, v.checker().sealKey(n))
	_ = json.Unmarshal([]byte(text), &first)
	same(first.Last, n)
	same(first.Last-1, n-1)
	same(1, 0)
	m, err := v.Full(ctx, w.number, false)
	if err != nil || !m.Done || m.Seal != n || m.Batch != w.number || m.FinishedBatch != w.number || m.FinishedAt == "" {
		t.Fatal(m, err)
	}
	want(t, w, []Instruction{ask("transfer", "after", "issuer", "alice", "1")}, Done)
	if m, err = v.Full(ctx, w.number, false); err != nil || m.Batch != w.number {
		t.Fatal(m, err)
	}
	same(w.number, n)
}

// Inside checked, seal is a function.
type sealText = seal

// full is a journal with several seals and an open end.
func full(t *testing.T) (*doubles.Store, *doubles.Engine, *Writer, uint64) {
	st, db, w := ended(t)
	s := small("t", st, db)
	if err := s.Advance(ctx, w.number-3); err != nil || s.sealed < 3 {
		t.Fatal(err, s.sealed)
	}
	return st, db, w, s.sealed
}

// A lost call never gives a wrong answer, and the next check goes on after the
// last mark.
func TestFullCheckContinues(t *testing.T) {
	st, db, w, n := full(t)
	before, order := maps.Clone(st.Data), slices.Clone(db.Order)
	f := &doubles.Fault{}
	st.Fault, db.Fault = f, f
	if _, err := (View{"t", st, db}).Full(ctx, w.number, false); err != nil {
		t.Fatal(err)
	}
	all := f.Calls
	shorter := 0
	for at := 1; at <= all; at++ {
		for _, after := range []bool{false, true} {
			st, db, w, _ := full(t)
			v := View{"t", st, db}
			f := &doubles.Fault{At: at, After: after}
			st.Fault, db.Fault = f, f
			if _, err := v.Full(ctx, w.number, false); err != ErrUnknown {
				t.Fatal(at, after, err)
			}
			f = &doubles.Fault{}
			st.Fault, db.Fault = f, f
			m, err := v.Full(ctx, w.number, false)
			if err != nil || !m.Done || m.Seal != n || m.Batch != w.number {
				t.Fatal(at, after, m, err)
			}
			if f.Calls < all*2/3 {
				shorter++
			}
			if !slices.Equal(db.Order, order) {
				t.Fatal("a check wrote to the engine")
			}
			for k, text := range before {
				if st.Data[k] != text {
					t.Fatal("a check changed a record")
				}
				delete(st.Data, k)
			}
			for k := range st.Data {
				if !strings.HasPrefix(k, "b1-check-") {
					t.Fatal("a check added", k)
				}
			}
		}
	}
	if shorter == 0 {
		t.Fatal("no check continued after a seal")
	}
	t.Log("lost each of", all, "calls, before and after;", shorter, "of", 2*all, "continued well past the start")
}

// Old damage is found by the full check. The quick one covers only what came
// after the seal, and must find damage there.
func TestCheckMismatch(t *testing.T) {
	type change = func(*doubles.Store, *doubles.Engine, *Writer, uint64)
	edit := func(st *doubles.Store, k, a, b string) {
		if !strings.Contains(st.Data[k], a) {
			t.Fatal("nothing to change", a)
		}
		st.Data[k] = strings.Replace(st.Data[k], a, b, 1)
	}
	sealKey := func(n uint64) string { return (&Sealer{Tenant: "t"}).sealKey(n) }
	page := func(st *doubles.Store, n uint64) string {
		var c seal
		_ = json.Unmarshal([]byte(st.Data[sealKey(n)]), &c)
		return (&Sealer{Tenant: "t"}).pageKey(c.Accounts.Root)
	}
	quiet := map[string]change{ // Before the last seal.
		"an old batch":      func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ uint64) { edit(st, w.batchKey(9), `"3"`, `"4"`) },
		"an old batch lost": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ uint64) { delete(st.Data, w.batchKey(9)) },
		"an old result": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ uint64) {
			edit(st, w.resultKey(9), "exceeds_credits", "exceeds_debits")
		},
		"an old refusal and its result": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ uint64) {
			edit(st, w.resultKey(9), "exceeds_credits", "exceeds_debits")
			edit(st, w.refusalKey("n0"), "exceeds_credits", "exceeds_debits")
		},
		"an old seal": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, _ uint64) {
			edit(st, sealKey(1), `"refusals":`, `"refusals":1`)
		},
		"an old seal lost": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, _ uint64) { delete(st.Data, sealKey(2)) },
		"an old page lost": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, _ uint64) { delete(st.Data, page(st, 1)) },
		"an old transfer lost": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, _ uint64) {
			db.Order = slices.Delete(db.Order, 2, 3)
		},
	}
	loud := map[string]change{ // After it, or in what it lists.
		"a new batch": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ uint64) {
			edit(st, w.batchKey(w.number), `long`, `lang`)
		},
		"a new result lost": func(st *doubles.Store, _ *doubles.Engine, w *Writer, _ uint64) {
			delete(st.Data, w.resultKey(w.number-1))
		},
		"the last seal": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, n uint64) {
			edit(st, sealKey(n), `"refusals":`, `"refusals":1`)
		},
		"a page of the last seal": func(st *doubles.Store, _ *doubles.Engine, _ *Writer, n uint64) {
			edit(st, page(st, n), `"v":"`, `"v":"1`)
		},
		"the newest transfer": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, _ uint64) {
			for i := len(db.Order) - 1; ; i-- { // The newest of all is a seal.
				if db.Transfers[db.Order[i]].Ledger == book {
					db.Order = slices.Delete(db.Order, i, i+1)
					return
				}
			}
		},
		"a transfer only in the engine": func(_ *doubles.Store, db *doubles.Engine, w *Writer, _ uint64) {
			x := tb.Transfer{ID: tb.ToUint128(99), Ledger: book, Code: 1, Amount: tb.ToUint128(1), UserData32: uint32(w.number),
				DebitAccountID: accountID("t", book, "issuer"), CreditAccountID: accountID("t", book, "alice")}
			if db.One(x) != tb.TransferCreated {
				t.Fatal("no stray transfer")
			}
		},
		"the total of an account at rest": func(_ *doubles.Store, db *doubles.Engine, _ *Writer, _ uint64) {
			h := db.History[accountID("t", book, "issuer")]
			for i := range h {
				h[i].DebitsPosted = tb.ToUint128(1)
			}
		},
	}
	for found, cases := range map[bool]map[string]change{false: quiet, true: loud} {
		for name, do := range cases {
			st, db, w, n := full(t)
			do(st, db, w, n)
			v := View{"t", st, db}
			if m, err := v.Full(ctx, w.number, false); err != ErrMismatch {
				t.Errorf("full, %s: %v %v", name, m, err)
			}
			if m, err := v.Checked(ctx); err != nil || m.Done || m.FinishedAt != "" {
				t.Errorf("%s was noted as finished: %v %v", name, m, err)
			}
			_, since, err := v.Quick(ctx, book, w.number)
			if found && err != ErrMismatch || !found && (err != nil || since != n) {
				t.Errorf("quick, %s: %d %v", name, since, err)
			}
		}
	}
}

// A note that does not fit its seal is not trusted, and fresh ignores it.
func TestCheckDoesNotTrustItsNotes(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		st, db, w, n := full(t)
		v := View{"t", st, db}
		m := Mark{Tenant: "t", Number: 1, Seal: n, Digest: digest("x"), Batch: w.number}
		if fresh {
			m.Digest = digest(st.Data[v.checker().sealKey(n)])
		}
		raw, _ := json.Marshal(m)
		st.Data[v.markKey(1)] = string(raw)
		delete(st.Data, w.batchKey(9))
		if _, err := v.Full(ctx, w.number, fresh); err != ErrMismatch {
			t.Fatal(fresh, err)
		}
	}
}

// Nothing is sealed after a full check stopped the customer.
func TestStopEndsSealing(t *testing.T) {
	st, db, w := ended(t)
	s := small("t", st, db)
	s.Stop(ErrMismatch)
	s.wrote(w.number, 1)
	s.run(ctx) // It returns only because the customer is stopped.
	if err := s.Advance(ctx, w.number); err != ErrMismatch {
		t.Fatal(err)
	}
	if n, err := search(s.has); err != nil || n != 0 {
		t.Fatal("sealed after the stop", n, err)
	}
}
