package batch

import (
	"bufio"
	"context"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abakuc/latinum/internal/batch/doubles"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// book is the ledger in use. A ledger belongs to one customer, so every case of
// the suite takes a new one, because they share one store there.
var book uint32 = 80100

var ctx = context.Background()

func ask(kind, request string, f ...string) Instruction {
	i := Instruction{Kind: kind, Request: request, Ledger: book}
	switch kind {
	case "ledger":
		i.Asset = "GBP"
	case "account":
		i.Account, i.Normal = f[0], f[1]
	case "transfer", "reserve":
		i.Debit, i.Credit, i.Amount = f[0], f[1], f[2]
	case "linked":
		i.Debit, i.Credit, i.Amount, i.SecondDebit, i.SecondCredit, i.SecondAmount = f[0], f[1], f[2], f[3], f[4], f[5]
	case "partial":
		i.Pending, i.Amount = f[0], f[1]
	default:
		i.Pending = f[0]
	}
	return i
}

func opening(t *testing.T, tenant string, st Store, db Engine) *Writer {
	t.Helper()
	w := &Writer{Tenant: tenant, Store: st, Engine: db}
	if err := w.Open(ctx); err != nil {
		t.Fatal(err)
	}
	for _, i := range []Instruction{ask("ledger", "L"), ask("account", "A1", "issuer", "debit"), ask("account", "A2", "alice", "credit"), ask("account", "A3", "bob", "credit")} {
		want(t, w, []Instruction{i}, Done)
	}
	return w
}

func words(a []Answer) string {
	out := make([]string, len(a))
	for i := range a {
		out[i] = a[i].Outcome
	}
	return strings.Join(out, " ")
}

func want(t *testing.T, w *Writer, batch []Instruction, answers string) {
	t.Helper()
	got, err := w.Submit(ctx, batch)
	if err != nil || words(got) != answers {
		t.Fatalf("%v: %.200q %v, want %.200q", batch[0], words(got), err, answers)
	}
}

func total(t *testing.T, w *Writer, name string) string {
	t.Helper()
	rows, err := w.Engine.LookupAccounts([]tb.Uint128{accountID(w.Tenant, book, name)})
	if err != nil || len(rows) != 1 {
		t.Fatal(name, err, len(rows))
	}
	a := rows[0]
	return fmt.Sprint(a.DebitsPosted.BigInt(), a.CreditsPosted.BigInt(), a.DebitsPending.BigInt(), a.CreditsPending.BigInt())
}

// suite holds the decisions that must be the same on the double and on the
// real engine.
// both is an engine that can be written and compared.
type both interface {
	Engine
	History
}

func suite(t *testing.T, db both, shelves func() Store) {
	defer func(n uint32) { book = n }(book)
	t.Run("decisions", func(t *testing.T) {
		book++
		w := opening(t, "decisions", shelves(), db)
		want(t, w, []Instruction{ask("transfer", "1", "issuer", "alice", "100")}, "ok")
		// One refusal leaves the others alone. A pair stands or falls together.
		mixed := []Instruction{
			ask("transfer", "2", "alice", "bob", "10"), ask("transfer", "3", "alice", "bob", "500"),
			ask("linked", "4", "alice", "bob", "5", "issuer", "alice", "5"), ask("linked", "5", "alice", "bob", "5", "bob", "alice", "900"),
			ask("reserve", "6", "alice", "bob", "20"), ask("transfer", "7", "alice", "nobody", "1"), ask("post", "8", "none"),
		}
		answers := "ok refused ok refused ok conflict conflict"
		want(t, w, mixed, answers)
		before := total(t, w, "alice") + total(t, w, "bob")
		want(t, w, mixed, answers)
		if after := total(t, w, "alice") + total(t, w, "bob"); after != before {
			t.Fatal(before, after)
		}
		// Any request ID with other terms is a conflict, whatever became of it.
		want(t, w, []Instruction{
			ask("transfer", "2", "alice", "bob", "11"), ask("transfer", "3", "alice", "bob", "1"),
			ask("transfer", "4", "alice", "bob", "1"), ask("transfer", "5", "alice", "bob", "1"),
			ask("linked", "1", "alice", "bob", "1", "alice", "bob", "1"),
		}, "conflict conflict conflict conflict conflict")
		want(t, w, []Instruction{ask("partial", "9", "6", "20")}, "conflict")
		want(t, w, []Instruction{ask("partial", "10", "6", "15"), ask("void", "11", "6")}, "ok refused")
		want(t, w, []Instruction{ask("void", "11", "6")}, "refused")
		// The engine itself does not remember this refusal.
		want(t, w, []Instruction{ask("transfer", "11", "alice", "bob", "1")}, "conflict")
		if got := total(t, w, "bob"); got != "0 30 0 0" {
			t.Fatal(got)
		}
		want(t, w, []Instruction{ask("ledger", "L")}, Done)
		want(t, w, []Instruction{ask("account", "A2", "alice", "debit")}, Conflict)
		want(t, w, []Instruction{ask("account", "A9", "alice", "credit")}, Conflict)
	})
	t.Run("settled", func(t *testing.T) {
		book++
		w := opening(t, "settled", shelves(), db)
		old := ask("transfer", "1", "issuer", "alice", "100")
		old.SettledAt = "2024-03-01T09:30:00Z"
		hold := ask("reserve", "2", "alice", "bob", "10")
		take := ask("post", "3", "2")
		take.SettledAt = "2026-12-30T16:00:00.5Z"
		start := uint64(time.Now().Add(-time.Minute).UnixNano())
		want(t, w, []Instruction{old, hold}, "ok ok")
		want(t, w, []Instruction{take}, Done)
		rows, err := db.LookupTransfers([]tb.Uint128{transferID("settled", "1", 0), transferID("settled", "2", 0), transferID("settled", "3", 0)})
		if err != nil || len(rows) != 3 {
			t.Fatal(err, rows)
		}
		for i, text := range []string{old.SettledAt, "", take.SettledAt} {
			at := uint64(0)
			if text != "" {
				v, _ := time.Parse(time.RFC3339Nano, text)
				at = uint64(v.UnixNano())
			}
			if rows[i].UserData64 != at || rows[i].Timestamp < start {
				t.Fatal(text, rows[i])
			}
		}
		// A repeat with another date, or with none, is not the same instruction.
		moved, none := old, old
		moved.SettledAt, none.SettledAt = "2024-03-02T09:30:00Z", ""
		want(t, w, []Instruction{old}, Done)
		want(t, w, []Instruction{moved}, Conflict)
		want(t, w, []Instruction{none}, Conflict)
		ahead := ask("transfer", "4", "issuer", "alice", "1")
		ahead.SettledAt = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
		want(t, w, []Instruction{ahead}, Invalid)
		for _, bad := range []string{"2024-02-30", "2024-3-1", time.Now().Add(72 * time.Hour).UTC().Format(time.DateOnly), "2024-03-01T09:30:00+01:00", "2024-03-01T09:30:00.50Z", "1969-01-01T00:00:00Z", "2500-01-01T00:00:00Z"} {
			ahead.SettledAt = bad
			want(t, w, []Instruction{ahead}, Invalid)
		}
		// A date is not the same as midnight on that date.
		day := ask("transfer", "6", "issuer", "alice", "1")
		day.SettledAt = "2024-03-01"
		want(t, w, []Instruction{day}, Done)
		day.SettledAt = "2024-03-01T00:00:00Z"
		want(t, w, []Instruction{day}, Conflict)
		hold.Request, hold.SettledAt = "5", old.SettledAt
		want(t, w, []Instruction{hold}, Invalid)
	})
	t.Run("same with and without batches", func(t *testing.T) {
		var got [2]string
		for k, size := range []int{1, 50} {
			book++
			w := opening(t, fmt.Sprint("size", size), shelves(), db)
			want(t, w, []Instruction{ask("transfer", "0", "issuer", "alice", "700")}, Done)
			var all []Instruction
			for i := range 200 {
				all = append(all, ask([]string{"transfer", "reserve"}[i%2], fmt.Sprint("p", i), []string{"alice", "bob"}[i/3%2], []string{"bob", "alice"}[i/3%2], fmt.Sprint(i*7%60+1)))
			}
			for i := 0; i < len(all); i += size {
				a, err := w.Submit(ctx, all[i:i+size])
				if err != nil {
					t.Fatal(err)
				}
				got[k] += words(a) + " "
			}
			got[k] += total(t, w, "alice") + total(t, w, "bob")
		}
		if got[0] != got[1] || !strings.Contains(got[0], Refused) {
			t.Fatal(got)
		}
	})
	t.Run("reconciled", func(t *testing.T) {
		book++
		st := shelves()
		w := opening(t, "reconciled", st, db)
		v := View{"reconciled", st, db}
		paid := ask("transfer", "1", "issuer", "alice", "100")
		paid.SettledAt = "2024-03-01"
		want(t, w, []Instruction{paid, ask("transfer", "2", "bob", "alice", "1")}, "ok refused")
		want(t, w, []Instruction{ask("reserve", "3", "alice", "bob", "30"), ask("linked", "4", "alice", "bob", "5", "issuer", "alice", "7")}, "ok ok")
		early, err := v.Point(ctx)
		if err != nil || early != 6 {
			t.Fatal(early, err)
		}
		want(t, w, []Instruction{ask("partial", "5", "3", "20"), ask("reserve", "6", "alice", "bob", "2")}, "ok ok")
		want(t, w, []Instruction{ask("void", "7", "6"), ask("post", "8", "3")}, "ok refused")
		// The earlier point keeps its answer after later payments.
		for to, expected := range map[uint64]string{
			early: "[{issuer debit 107 0 0 0} {alice credit 5 107 30 0} {bob credit 0 5 0 30}]",
			8:     "[{issuer debit 107 0 0 0} {alice credit 25 107 0 0} {bob credit 0 25 0 0}]",
		} {
			if got, err := v.Reconcile(ctx, book, to); err != nil || fmt.Sprint(got) != expected {
				t.Fatal(to, got, err)
			}
		}
		lines, next, err := v.Statement(ctx, book, Position{}, 8, false)
		if err != nil || len(lines) != 10 || next != (Position{9, 0}) {
			t.Fatal(lines, next, err)
		}
		recorded, err := time.Parse(time.RFC3339Nano, lines[4].RecordedAt)
		if err != nil || lines[4].SettledAt != "2024-03-01" || time.Since(recorded) > 10*time.Minute || lines[5].SettledAt != "" {
			t.Fatal(lines[4], lines[5])
		}
		lines, _, err = v.Statement(ctx, book, Position{}, 8, true)
		if err != nil || len(lines) != 2 || lines[0].Codes[0] != "exceeds_credits" || lines[1].RecordedAt != "" {
			t.Fatal(lines, err)
		}
	})
	t.Run("sealed", func(t *testing.T) { sealed(t, db, shelves) })
	t.Run("checked", func(t *testing.T) { checked(t, db, shelves) })
	t.Run("largest", func(t *testing.T) {
		book++
		w := opening(t, "largest", shelves(), db)
		long := strings.Repeat("n", 64)
		want(t, w, []Instruction{ask("account", "A4", long, "credit")}, Done)
		var full []Instruction
		for i := range MaxInstructions {
			e := ask("transfer", fmt.Sprintf("%064d", i), "issuer", long, "1")
			e.SettledAt = "2026-12-30T16:00:00.123456789Z"
			full = append(full, e)
		}
		for !fits(full) {
			full = full[:len(full)-1]
		}
		r := record{Tenant: w.Tenant, Number: w.number + 1, Previous: w.previous, Instructions: full}
		if n := len(r.text()); n < MaxBytes*9/10 || n > MaxBytes {
			t.Fatal(n)
		}
		want(t, w, full, strings.TrimSpace(strings.Repeat("ok ", len(full))))
		next := &Writer{Tenant: "largest", Store: w.Store, Engine: db}
		if err := next.Open(ctx); err != nil {
			t.Fatal(err)
		}
		want(t, next, full[:1], Done)
		if got := total(t, next, long); got != fmt.Sprint("0 ", len(full), " 0 0") {
			t.Fatal(got)
		}
		if _, err := (View{"largest", w.Store, db}).Reconcile(ctx, book, next.number); err != nil {
			t.Fatal(err)
		}
	})
	// Lose every call of one batch in turn, before and after it took effect.
	t.Run("failures", func(t *testing.T) {
		answers := ""
		calls := 1
		for at := 0; at <= calls; at++ {
			for _, after := range []bool{false, true} {
				book++
				tenant := fmt.Sprint("lost-", at, "-", after)
				st := shelves()
				w := opening(t, tenant, st, db)
				want(t, w, []Instruction{ask("transfer", "0", "issuer", "alice", "50"), ask("reserve", "H", "alice", "bob", "3")}, "ok ok")
				want(t, w, []Instruction{ask("post", "P", "H")}, Done)
				f := &doubles.Fault{At: at, After: after}
				w.Store, w.Engine = weakStore{st, f}, weakEngine{db, f}
				batch := batchOf(10)
				if _, err := w.Submit(ctx, batch); (err != nil) != (at > 0) {
					t.Fatal(at, after, err)
				}
				if at == 0 {
					calls = f.Calls
				}
				next := &Writer{Tenant: tenant, Store: st, Engine: db}
				if err := next.Open(ctx); err != nil {
					t.Fatal(at, after, err)
				}
				got, err := next.Submit(ctx, batch)
				if err != nil {
					t.Fatal(at, after, err)
				}
				if _, err := (View{tenant, st, db}).Reconcile(ctx, book, next.number); err != nil {
					t.Fatal(at, after, err)
				}
				if s := words(got) + total(t, next, "alice") + total(t, next, "bob"); answers == "" {
					answers = s
				} else if s != answers {
					t.Fatal(at, after, s, answers)
				}
			}
		}
		t.Log("lost each of", calls, "calls, before and after")
	})
}

// weakStore and weakEngine lose one call of the store and engine they wrap.
type weakStore struct {
	Store
	*doubles.Fault
}

func (s weakStore) Get(c context.Context, k string) (v string, err error) {
	if lost := s.Around(func() { v, err = s.Store.Get(c, k) }); lost != nil {
		return "", lost
	}
	return
}
func (s weakStore) Create(c context.Context, k, value string) (v string, err error) {
	if lost := s.Around(func() { v, err = s.Store.Create(c, k, value) }); lost != nil {
		return "", lost
	}
	return
}

type weakEngine struct {
	Engine
	*doubles.Fault
}

func (e weakEngine) LookupTransfers(ids []tb.Uint128) (v []tb.Transfer, err error) {
	if lost := e.Around(func() { v, err = e.Engine.LookupTransfers(ids) }); lost != nil {
		return nil, lost
	}
	return
}
func (e weakEngine) CreateTransfers(rows []tb.Transfer) (v []tb.CreateTransferResult, err error) {
	if lost := e.Around(func() { v, err = e.Engine.CreateTransfers(rows) }); lost != nil {
		return nil, lost
	}
	return
}

func TestDouble(t *testing.T) {
	suite(t, doubles.NewEngine(), func() Store { return doubles.NewStore() })
}

// TestEngine runs the same cases on a private development replica on loopback,
// and on the provider store that LATINUM_STORE names, if any.
func TestEngine(t *testing.T) {
	bin := os.Getenv("LATINUM_ENGINE")
	if bin == "" {
		t.Skip("LATINUM_ENGINE does not name a TigerBeetle binary")
	}
	small := replica(t, bin)
	if err := (&Writer{Tenant: "small", Store: doubles.NewStore(), Engine: small}).Open(ctx); err != ErrEngine {
		t.Fatal("a request limit that is too low was accepted", err)
	}
	small.Close()
	// Development mode takes only 32 KB in one request. Production takes 1 MB.
	db := replica(t, bin, "--experimental", "--limit-request=1MiB")
	defer db.Close()
	shelves := func() Store { return doubles.NewStore() }
	if url := os.Getenv("LATINUM_STORE"); url != "" {
		shelves = func() Store { return Remote{url} }
	}
	suite(t, db, shelves)
}

func replica(t *testing.T, bin string, more ...string) tb.Client {
	t.Helper()
	file := filepath.Join(t.TempDir(), "batch.tigerbeetle")
	if out, err := exec.Command(bin, "format", "--cluster=7002", "--replica=0", "--replica-count=1", "--development", file).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	cmd := exec.Command(bin, append(append([]string{"start", "--addresses=127.0.0.1:0", "--development"}, more...), file)...)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	port := make(chan string, 1)
	go func() {
		defer close(port)
		found := regexp.MustCompile(`listening on (127\.0\.0\.1:[0-9]+)$`)
		for scan := bufio.NewScanner(pipe); scan.Scan(); {
			if m := found.FindStringSubmatch(scan.Text()); m != nil {
				port <- m[1]
			} else if strings.Contains(scan.Text(), "error") {
				t.Log(scan.Text())
			}
		}
	}()
	address, ok := <-port
	if !ok {
		t.Fatal("the replica did not start")
	}
	db, err := tb.NewClient(tb.ToUint128(7002), address)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// batchOf mixes accepted, refused and paired instructions.
func batchOf(n int) (out []Instruction) {
	for i := range n {
		switch id := fmt.Sprint("x", i); {
		case i%5 == 1:
			out = append(out, ask("transfer", id, "alice", "bob", "1000000"))
		case i%5 == 2:
			out = append(out, ask("linked", id, "alice", "bob", "1", "issuer", "alice", "1"))
		case i%5 == 3:
			out = append(out, ask("linked", id, "alice", "bob", "1", "bob", "alice", "1000000"))
		case i == 4:
			out = append(out, ask("void", id, "H"))
		default:
			out = append(out, ask("transfer", id, "alice", "bob", "1"))
		}
	}
	return
}

// TestEveryFailure loses each call in turn, before and after it took effect,
// and lets a new host finish. The end must be as if nothing had happened.
func TestEveryFailure(t *testing.T) {
	for _, size := range []int{1, 2, 10, 1000} {
		// One writer has no concurrent work, so the race detector finds nothing
		// here and makes the large size very slow. Run it with -race -short, and
		// once in full without -race.
		if size == 1000 && testing.Short() {
			continue
		}
		t.Run(fmt.Sprint(size), func(t *testing.T) { everyFailure(t, size) })
	}
}

func everyFailure(t *testing.T, size int) {
	run := func(t *testing.T, f *doubles.Fault) (string, string) {
		st, db := doubles.NewStore(), doubles.NewEngine()
		w := opening(t, "t", st, db)
		want(t, w, []Instruction{ask("transfer", "0", "issuer", "alice", "5000"), ask("reserve", "H", "alice", "bob", "3")}, "ok ok")
		want(t, w, []Instruction{ask("post", "P", "H")}, Done)
		batch := batchOf(size)
		st.Fault, db.Fault = f, f
		first, err := w.Submit(ctx, batch)
		if err != nil {
			if _, again := w.Submit(ctx, batch); again == nil {
				t.Fatal("a writer went on after an unknown outcome")
			}
		}
		if f != nil && f.At > 0 && f.Fired != (err != nil) {
			t.Fatal(size, f.At, f.After, "a lost call was not reported")
		}
		st.Fault, db.Fault = nil, nil
		next := &Writer{Tenant: "t", Store: st, Engine: db}
		if err := next.Open(ctx); err != nil {
			t.Fatal(size, f, err)
		}
		second, err := next.Submit(ctx, batch)
		if err != nil || len(first) > 0 && words(first) != words(second) {
			t.Fatal(size, f, err)
		}
		return words(second), total(t, next, "alice") + "/" + total(t, next, "bob")
	}
	counter := &doubles.Fault{}
	answers, totals := run(t, counter)
	step := 1
	if counter.Calls > 60 {
		step = counter.Calls / 40 // The refusal records are all alike.
	}
	points := 0
	for at := 1; at <= counter.Calls; at++ {
		if at > 12 && at < counter.Calls-12 && at%step != 0 {
			continue
		}
		for _, after := range []bool{false, true} {
			points++
			t.Run(fmt.Sprint("call ", at, " after ", after), func(t *testing.T) {
				t.Parallel()
				if a, b := run(t, &doubles.Fault{At: at, After: after}); a != answers || b != totals {
					t.Fatalf("%s, want %s", b, totals)
				}
			})
		}
	}
	t.Logf("batches of %d: %d calls, %d failures", size, counter.Calls, points)
}

func TestSecondHost(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	old := opening(t, "t", st, db)
	want(t, old, []Instruction{ask("transfer", "1", "issuer", "alice", "10")}, Done)
	fresh := &Writer{Tenant: "t", Store: st, Engine: db}
	if err := fresh.Open(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, fresh, []Instruction{ask("transfer", "2", "issuer", "alice", "10")}, Done)
	if _, err := old.Submit(ctx, []Instruction{ask("transfer", "3", "issuer", "alice", "10")}); err == nil {
		t.Fatal("the old host posted")
	}
	if got := total(t, fresh, "alice"); got != "0 20 0 0" {
		t.Fatal(got)
	}
	if err := old.Open(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, old, []Instruction{ask("transfer", "3", "issuer", "alice", "10")}, Done)
}

func TestLostRecords(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	w := opening(t, "t", st, db)
	for i := range 5 {
		want(t, w, []Instruction{ask("transfer", fmt.Sprint(i), "issuer", "alice", "10")}, Done)
	}
	last := w.number
	for name, k := range map[string]string{"last batch": w.batchKey(last), "previous batch": w.batchKey(last - 1), "previous result": w.resultKey(last - 1)} {
		for _, value := range []string{"", "{}", strings.Replace(st.Data[k], `"10"`, `"11"`, 1)} {
			kept := st.Data[k]
			if value == kept {
				continue
			}
			st.Data[k] = value
			if err := (&Writer{Tenant: "t", Store: st, Engine: db}).Open(ctx); err == nil {
				t.Errorf("%s changed to %.40q was not noticed", name, value)
			}
			st.Data[k] = kept
		}
	}
	// Losing only the last result is what a stopped host leaves behind.
	kept := st.Data[w.resultKey(last)]
	delete(st.Data, w.resultKey(last))
	if err := (&Writer{Tenant: "t", Store: st, Engine: db}).Open(ctx); err != nil || st.Data[w.resultKey(last)] != kept {
		t.Fatal(err)
	}
}

func TestCustomersAreSeparate(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	opening(t, "one", st, db)
	two := &Writer{Tenant: "two", Store: st, Engine: db}
	if err := two.Open(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, two, []Instruction{ask("ledger", "L")}, Conflict)
	want(t, two, []Instruction{ask("account", "A", "alice", "credit")}, Conflict)
	want(t, two, []Instruction{ask("transfer", "1", "issuer", "alice", "1")}, Conflict)
}

// limited allows everything up to a limit.
type limited int64

func (l limited) Allow(context.Context, Instruction) bool          { return true }
func (l limited) Limit() *big.Int                                  { return big.NewInt(int64(l)) }
func (l limited) Reviews() bool                                    { return false }
func (l limited) Reviewed(context.Context, Instruction, bool) bool { return false }

func TestHourlyLimit(t *testing.T) {
	want := func(t *testing.T, w *Writer, batch []Instruction, answers string) {
		t.Helper()
		guards := make([]Guard, len(batch))
		for i := range guards {
			guards[i] = limited(100)
		}
		if got, err := w.Submit(ctx, batch, guards...); err != nil || words(got) != answers {
			t.Fatalf("%v: %q %v, want %q", batch[0], words(got), err, answers)
		}
	}
	st, db := doubles.NewStore(), doubles.NewEngine()
	now := time.Now()
	opening(t, "t", st, db)
	open := func() *Writer {
		w := &Writer{Tenant: "t", Store: st, Engine: db, Hourly: true, Now: func() time.Time { return now }}
		if err := w.Open(ctx); err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := open()
	want(t, w, []Instruction{ask("transfer", "1", "issuer", "alice", "60"), ask("transfer", "2", "issuer", "alice", "41"), ask("reserve", "3", "issuer", "alice", "40")}, "ok denied ok")
	want(t, w, []Instruction{ask("post", "4", "3")}, Done)
	w = open()
	want(t, w, []Instruction{ask("transfer", "5", "issuer", "alice", "1")}, Denied)
	// A payment that settled long ago still counts when it is recorded.
	late := ask("transfer", "6", "issuer", "alice", "1")
	late.SettledAt = "2020-01-01T00:00:00Z"
	want(t, w, []Instruction{late}, Denied)
	now = now.Add(2 * time.Hour)
	db.Clock = uint64(now.UnixNano())
	want(t, w, []Instruction{late}, Done)
	want(t, open(), []Instruction{ask("transfer", "7", "issuer", "alice", "100")}, Denied)
	// Refused now, and still refused when the limit is used up.
	over := ask("transfer", "8", "bob", "alice", "50")
	want(t, w, []Instruction{over}, Refused)
	want(t, w, []Instruction{ask("transfer", "9", "issuer", "alice", "99")}, Done)
	want(t, w, []Instruction{over}, Refused)
	over.Amount = "51"
	want(t, w, []Instruction{over}, Conflict)
}

func TestInvalidBatches(t *testing.T) {
	w := opening(t, "t", doubles.NewStore(), doubles.NewEngine())
	pay := ask("transfer", "1", "issuer", "alice", "1")
	big1 := ask("transfer", "2", "issuer", "alice", new(big.Int).Add(maxAmount, big.NewInt(1)).String())
	extra := pay
	extra.Asset = "GBP"
	for name, b := range map[string][]Instruction{
		"twice": {pay, pay}, "own hold": {ask("reserve", "2", "issuer", "alice", "1"), ask("post", "3", "2")},
		"registration": {ask("account", "9", "x", "credit"), pay}, "large": {big1}, "extra field": {extra}, "too many": make([]Instruction, MaxInstructions+1),
	} {
		if a, err := w.Submit(ctx, b); err != nil || a[0].Outcome != Invalid {
			t.Error(name, a[0], err)
		}
	}
	if w.number != 4 {
		t.Fatal(w.number)
	}
}

func TestQueue(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	q := NewQueue(&Writer{Tenant: "t", Store: st, Engine: db}, nil)
	for _, i := range []Instruction{ask("ledger", "L"), ask("account", "A1", "issuer", "debit"), ask("account", "A2", "alice", "credit")} {
		if a := q.One(ctx, i, nil); a.Outcome != Done {
			t.Fatal(a)
		}
	}
	before := db.Requests
	var wait sync.WaitGroup
	for i := range 2000 {
		wait.Go(func() {
			// Every request is sent twice, and has one effect.
			if a := q.One(ctx, ask("transfer", fmt.Sprint(i/2), "issuer", "alice", "1"), nil); a.Outcome != Done {
				t.Error(a)
			}
		})
	}
	wait.Wait()
	t.Log("2000 requests took", db.Requests-before, "engine requests")
	if a := q.Batch(ctx, []Instruction{ask("reserve", "H", "issuer", "alice", "5"), ask("transfer", "Z", "alice", "issuer", "5000")}, nil); words(a) != "ok refused" {
		t.Fatal(a)
	}
	q.Close()
	if a := q.One(ctx, ask("transfer", "late", "issuer", "alice", "1"), nil); a.Outcome != Unknown {
		t.Fatal(a)
	}
	if a := db.Accounts[accountID("t", book, "alice")]; a.CreditsPosted != tb.ToUint128(1000) {
		t.Fatal(a.CreditsPosted)
	}
}

// TestFlat checks that the work of a payment does not grow with the journal.
func TestFlat(t *testing.T) {
	st, db := doubles.NewStore(), doubles.NewEngine()
	w := opening(t, "t", st, db)
	cost := func(i int) string {
		g, p, r := st.Gets, st.Puts, db.Requests
		want(t, w, []Instruction{ask("transfer", fmt.Sprint(i), "issuer", "alice", "1")}, Done)
		return fmt.Sprint(st.Gets-g, st.Puts-p, db.Requests-r)
	}
	cost(0)
	first := cost(1)
	for i := 2; i < 5000; i++ {
		cost(i)
	}
	if last := cost(5000); last != first {
		t.Fatal(first, last)
	}
	g := st.Gets
	if err := (&Writer{Tenant: "t", Store: st, Engine: db}).Open(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("a payment makes reads, writes, engine requests:", first, "and a start after 5000 makes", st.Gets-g, "reads")
}
