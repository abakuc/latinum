package batch

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/abakuc/latinum/internal/batch/doubles"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// TestMismatch changes one side only. Each change must be found.
func TestMismatch(t *testing.T) {
	stray := func(d *doubles.Engine, batch uint32) {
		x := tb.Transfer{ID: tb.ToUint128(99), Ledger: book, Code: 1, Amount: tb.ToUint128(1), UserData32: batch,
			DebitAccountID: accountID("t", book, "issuer"), CreditAccountID: accountID("t", book, "alice")}
		if d.One(x) != tb.TransferCreated {
			t.Fatal("no stray transfer")
		}
	}
	for name, change := range map[string]func(*doubles.Store, *doubles.Engine, *Writer){
		"a transfer only in the engine":      func(_ *doubles.Store, d *doubles.Engine, _ *Writer) { stray(d, 0) },
		"one that claims a later batch":      func(_ *doubles.Store, d *doubles.Engine, _ *Writer) { stray(d, 900) },
		"one that names an earlier batch":    func(_ *doubles.Store, d *doubles.Engine, _ *Writer) { stray(d, 5) },
		"a transfer missing from the engine": func(_ *doubles.Store, d *doubles.Engine, _ *Writer) { d.Order = slices.Delete(d.Order, 1, 2) },
		"another amount": func(_ *doubles.Store, d *doubles.Engine, _ *Writer) {
			x := d.Transfers[d.Order[1]]
			x.Amount = tb.ToUint128(9)
			d.Transfers[d.Order[1]] = x
		},
		"another settled time": func(_ *doubles.Store, d *doubles.Engine, _ *Writer) {
			x := d.Transfers[d.Order[1]]
			x.UserData64 = 9
			d.Transfers[d.Order[1]] = x
		},
		"another total": func(_ *doubles.Store, d *doubles.Engine, _ *Writer) {
			h := d.History[accountID("t", book, "alice")]
			h[len(h)-1].CreditsPosted = tb.ToUint128(9)
		},
		"an account only in the engine": func(_ *doubles.Store, d *doubles.Engine, _ *Writer) {
			id := tb.ToUint128(98)
			d.Accounts[id] = &tb.Account{ID: id, Ledger: book, Code: 1, Timestamp: d.Transfers[d.Order[0]].Timestamp}
		},
		"a lost batch in the middle":  func(s *doubles.Store, _ *doubles.Engine, w *Writer) { delete(s.Data, w.batchKey(6)) },
		"a lost result in the middle": func(s *doubles.Store, _ *doubles.Engine, w *Writer) { delete(s.Data, w.resultKey(6)) },
		"a changed batch": func(s *doubles.Store, _ *doubles.Engine, w *Writer) {
			s.Data[w.batchKey(6)] = strings.Replace(s.Data[w.batchKey(6)], `"10"`, `"11"`, 1)
		},
	} {
		st, db := doubles.NewStore(), doubles.NewEngine()
		w := opening(t, "t", st, db)
		for i := range 5 {
			want(t, w, []Instruction{ask("transfer", fmt.Sprint(i), "issuer", "alice", "10")}, Done)
		}
		v := View{"t", st, db}
		if _, err := v.Reconcile(ctx, book, w.number); err != nil {
			t.Fatal(err)
		}
		change(st, db, w)
		if _, err := v.Reconcile(ctx, book, w.number); err == nil {
			t.Errorf("%s was not found", name)
		}
	}
}

// TestLostTail loses the end of the journal, which a search cannot see.
func TestLostTail(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	w := opening(t, "t", st, db)
	for i := range 5 {
		want(t, w, []Instruction{ask("transfer", fmt.Sprint(i), "issuer", "alice", "10")}, Done)
	}
	v := View{"t", st, db}
	delete(st.Data, w.batchKey(w.number))
	n, err := v.Point(ctx)
	if err != nil || n != w.number-1 {
		t.Fatal(n, err)
	}
	if _, err := v.Reconcile(ctx, book, n); err == nil {
		t.Fatal("a lost last batch was not found")
	}
}

// TestReadWhilePaying compares and lists while payments continue.
func TestReadWhilePaying(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	w := opening(t, "t", st, db)
	v := View{"t", st, db}
	q := NewQueue(w, nil)
	defer q.Close()
	stop := make(chan struct{})
	var payers sync.WaitGroup
	for p := range 4 {
		payers.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				if a := q.One(ctx, ask("transfer", fmt.Sprint(p, "-", i), "issuer", "alice", "1"), nil); a.Outcome != Done {
					t.Error(a)
				}
			}
		})
	}
	last := uint64(0)
	for range 20 {
		n, err := v.Point(ctx)
		if err != nil {
			t.Error(err)
			break
		}
		if _, err := v.Reconcile(ctx, book, n); err != nil {
			t.Error(n, err)
			break
		}
		last = n
	}
	close(stop)
	payers.Wait()
	t.Log("compared up to batch", last)

	// Every instruction is listed once, in whatever pages.
	n, _ := v.Point(ctx)
	seen, pages := map[string]bool{}, 0
	for at := (Position{}); at.Batch <= n; pages++ {
		lines, next, err := v.Statement(ctx, book, at, n, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range lines {
			if seen[l.Request] {
				t.Fatal("listed twice", l)
			}
			seen[l.Request] = true
		}
		at = next
	}
	if len(seen) != len(db.Order)+4 {
		t.Fatal(len(seen), len(db.Order))
	}
	t.Log(len(seen), "instructions in", pages, "pages")
}
