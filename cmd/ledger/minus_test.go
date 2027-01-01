package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abakuc/latinum/internal/batch"
	"github.com/abakuc/latinum/internal/batch/doubles"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// strict is an in-memory engine that applies the account flags as documented by
// TigerBeetle. TestConnected runs the same suite against the real engine.
type strict struct {
	fake
	failed map[tb.Uint128]bool
}

func find[T any](rows []T, match func(T) bool) *T {
	for i := range rows {
		if match(rows[i]) {
			return &rows[i]
		}
	}
	return nil
}
func (f *fake) LookupAccounts(ids []tb.Uint128) (out []tb.Account, err error) {
	for _, id := range ids {
		if a := find(f.accounts, func(a tb.Account) bool { return a.ID == id }); a != nil {
			out = append(out, *a)
		}
	}
	return
}
func (f *fake) LookupTransfers(ids []tb.Uint128) (out []tb.Transfer, err error) {
	for _, id := range ids {
		if t := find(f.transfers, func(t tb.Transfer) bool { return t.ID == id }); t != nil {
			out = append(out, *t)
		}
	}
	return
}
func (f *strict) QueryAccounts(q tb.QueryFilter) ([]tb.Account, error) {
	b := twoBooks{fake: f.fake}
	return b.QueryAccounts(q)
}
func (f *strict) QueryTransfers(q tb.QueryFilter) ([]tb.Transfer, error) {
	b := twoBooks{fake: f.fake}
	return b.QueryTransfers(q)
}
func (f *strict) CreateAccounts(a []tb.Account) ([]tb.CreateAccountResult, error) {
	a = slices.Clone(a)
	if got := find(f.accounts, func(x tb.Account) bool { return x.ID == a[0].ID }); got != nil && got.Flags != a[0].Flags {
		return []tb.CreateAccountResult{{Status: tb.AccountExistsWithDifferentFlags, Timestamp: got.Timestamp}}, nil
	}
	return f.fake.CreateAccounts(a)
}
func (f *strict) one(t tb.Transfer) tb.CreateTransferStatus {
	if find(f.transfers, func(x tb.Transfer) bool { return x.ID == t.ID }) != nil {
		return tb.TransferExists
	}
	if f.failed[t.ID] {
		return tb.TransferIDAlreadyFailed
	}
	d := find(f.accounts, func(a tb.Account) bool { return a.ID == t.DebitAccountID })
	c := find(f.accounts, func(a tb.Account) bool { return a.ID == t.CreditAccountID })
	add := func(x *tb.Uint128, n tb.Uint128, sign int) {
		v, m := x.BigInt(), n.BigInt()
		if sign < 0 {
			v.Sub(v, m)
		} else {
			v.Add(v, m)
		}
		*x = tb.BigIntToUint128(v)
	}
	switch flags := t.TransferFlags(); {
	case flags.PostPendingTransfer || flags.VoidPendingTransfer:
		held := find(f.transfers, func(x tb.Transfer) bool { return x.ID == t.PendingID })
		add(&d.DebitsPending, held.Amount, -1)
		add(&c.CreditsPending, held.Amount, -1)
		if flags.PostPendingTransfer {
			add(&d.DebitsPosted, t.Amount, 1)
			add(&c.CreditsPosted, t.Amount, 1)
		}
	default:
		over := func(own, spent, held tb.Uint128) bool {
			v := new(big.Int).Add(spent.BigInt(), held.BigInt())
			return v.Add(v, t.Amount.BigInt()).Cmp(own.BigInt()) > 0
		}
		wide := func(a, b tb.Uint128) bool {
			v := new(big.Int).Add(a.BigInt(), b.BigInt())
			return v.Add(v, t.Amount.BigInt()).BitLen() > 128
		}
		if wide(d.DebitsPosted, d.DebitsPending) {
			return tb.TransferOverflowsDebits
		}
		if wide(c.CreditsPosted, c.CreditsPending) {
			return tb.TransferOverflowsCredits
		}
		if d.AccountFlags().DebitsMustNotExceedCredits && over(d.CreditsPosted, d.DebitsPosted, d.DebitsPending) {
			return tb.TransferExceedsCredits
		}
		if c.AccountFlags().CreditsMustNotExceedDebits && over(c.DebitsPosted, c.CreditsPosted, c.CreditsPending) {
			return tb.TransferExceedsDebits
		}
		if flags.Pending {
			add(&d.DebitsPending, t.Amount, 1)
			add(&c.CreditsPending, t.Amount, 1)
		} else {
			add(&d.DebitsPosted, t.Amount, 1)
			add(&c.CreditsPosted, t.Amount, 1)
		}
	}
	t.Timestamp = uint64(len(f.transfers) + 1000)
	f.transfers = append(f.transfers, t)
	return tb.TransferCreated
}
func (f *strict) CreateTransfers(rows []tb.Transfer) ([]tb.CreateTransferResult, error) {
	f.writes++
	accounts, transfers := slices.Clone(f.accounts), slices.Clone(f.transfers)
	out := make([]tb.CreateTransferResult, len(rows))
	bad := -1
	for i, t := range rows {
		s := f.one(t)
		out[i].Status = s
		// In a linked pair the real engine lets only a new transfer continue the
		// chain. An exact retry answers exists and linked_event_failed.
		if s != tb.TransferCreated && (s != tb.TransferExists || len(rows) > 1) {
			if s == tb.TransferExceedsCredits || s == tb.TransferExceedsDebits {
				f.failed[t.ID] = true
			}
			bad = i
			break
		}
		out[i].Timestamp = find(f.transfers, func(x tb.Transfer) bool { return x.ID == t.ID }).Timestamp
	}
	if bad >= 0 {
		f.accounts, f.transfers = accounts, transfers
		for i := range out {
			if i != bad {
				out[i].Status = tb.TransferLinkedEventFailed
			}
			out[i].Timestamp = 7
		}
		if old := find(f.transfers, func(x tb.Transfer) bool { return x.ID == rows[bad].ID }); old != nil {
			out[bad].Timestamp = old.Timestamp
		}
	}
	return out, nil
}

// faulty changes one engine answer. It never changes the engine itself.
type faulty struct {
	engine
	results  func([]tb.CreateTransferResult) ([]tb.CreateTransferResult, error)
	accounts func([]tb.Account) []tb.Account
	lookup   func([]tb.Transfer) ([]tb.Transfer, error)
}

func (f faulty) CreateTransfers(rows []tb.Transfer) ([]tb.CreateTransferResult, error) {
	out, err := f.engine.CreateTransfers(rows)
	if err == nil && f.results != nil {
		return f.results(out)
	}
	return out, err
}
func (f faulty) QueryAccounts(q tb.QueryFilter) ([]tb.Account, error) {
	out, err := f.engine.QueryAccounts(q)
	if err == nil && f.accounts != nil {
		return f.accounts(slices.Clone(out)), nil
	}
	return out, err
}
func (f faulty) LookupTransfers(ids []tb.Uint128) ([]tb.Transfer, error) {
	out, err := f.engine.LookupTransfers(ids)
	if err == nil && f.lookup != nil {
		return f.lookup(out)
	}
	return out, err
}

// lossy loses the result record but keeps the claim, as if the host stopped.
type lossy struct{ store }

func (l lossy) call(ctx context.Context, path string, args ...string) (string, error) {
	if path == "commit" && strings.HasPrefix(args[0], "reg-done-") {
		return "", unknown
	}
	return l.store.call(ctx, path, args...)
}

type bench struct {
	t      *testing.T
	db     engine
	store  store
	tenant string
	ledger uint32
	serial int
	next   http.Handler // the shipped host, or nil for the reference
}

func (b *bench) handler() http.Handler {
	if b.next != nil {
		return b.next
	}
	return b.host(b.db, b.store)
}

func (b *bench) host(db engine, st store) *entryHost {
	return &entryHost{db: st, engine: db, server: server{grants: map[[32]byte]grant{sha256.Sum256([]byte("all")): {b.tenant, true, true, nil}}}}
}
func (b *bench) raw(s http.Handler, e entry) string {
	b.t.Helper()
	path := map[string]string{"ledger": "/ledgers", "account": "/accounts"}[e.Kind]
	if path == "" {
		path = "/transfers"
	}
	r := httptest.NewRequest("POST", path, strings.NewReader(e.text()))
	r.Header.Set("Authorization", "Bearer all")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	answer := strings.Trim(strings.TrimSpace(w.Body.String()), `"`)
	if w.Code == 200 {
		return "ok"
	}
	return answer
}
func (b *bench) want(e entry, answer string) {
	b.t.Helper()
	if got := b.raw(b.handler(), e); got != answer {
		b.t.Fatalf("%s: %s, want %s", e.text(), got, answer)
	}
}
func (b *bench) move(kind, debit, credit, amount string) entry {
	b.serial++
	return entry{Kind: kind, Ledger: b.ledger, Request: fmt.Sprintf("n%d", b.serial), Debit: debit, Credit: credit, Amount: amount}
}
func (b *bench) resolve(kind string, hold entry, amount string) entry {
	b.serial++
	return entry{Kind: kind, Ledger: b.ledger, Request: fmt.Sprintf("n%d", b.serial), Pending: hold.Request, Amount: amount}
}
func (b *bench) get(s http.Handler, path string, code int, out any) string {
	b.t.Helper()
	body := call(b.t, s, "all", path, "", code)
	if out != nil && json.Unmarshal([]byte(body), out) != nil {
		b.t.Fatal(body)
	}
	return body
}
func (b *bench) reconciled() []totals {
	b.t.Helper()
	var got struct{ Accounts []totals }
	b.get(b.handler(), fmt.Sprintf("/reconciliation?ledger=%d", b.ledger), 200, &got)
	return got.Accounts
}

// rule reads the engine directly and evaluates both sides without the host.
func (b *bench) rule(normal map[string]string) {
	b.t.Helper()
	for name, side := range normal {
		id := engineID(b.tenant, b.ledger, "account", name)
		if b.next != nil {
			id = batch.AccountID(b.tenant, b.ledger, name)
		}
		rows, err := b.db.LookupAccounts([]tb.Uint128{id})
		if err != nil || len(rows) != 1 {
			b.t.Fatal(name, err)
		}
		d := new(big.Int).Add(rows[0].DebitsPosted.BigInt(), rows[0].DebitsPending.BigInt())
		c := new(big.Int).Add(rows[0].CreditsPosted.BigInt(), rows[0].CreditsPending.BigInt())
		if side == "credit" && d.Cmp(rows[0].CreditsPosted.BigInt()) > 0 || side == "debit" && c.Cmp(rows[0].DebitsPosted.BigInt()) > 0 {
			b.t.Fatalf("%s is in minus: %+v", name, rows[0])
		}
	}
}

var chartOf = map[string]string{"issuer": "debit", "loans": "debit", "alice": "credit", "bob": "credit"}

func (b *bench) open() {
	b.t.Helper()
	b.want(entry{Kind: "ledger", Ledger: b.ledger, Request: "open", Asset: "GBP"}, "ok")
	for _, name := range []string{"issuer", "loans", "alice", "bob"} {
		b.want(entry{Kind: "account", Ledger: b.ledger, Request: "open-" + name, Account: name, Normal: chartOf[name]}, "ok")
	}
}

// neverMinus is the required comparison. It runs on the double and on the
// real engine with each provider's store.
func neverMinus(t *testing.T, db engine, st store, tenant string, ledger uint32, steps int) {
	b := &bench{t: t, db: db, store: st, tenant: tenant, ledger: ledger}
	b.open()
	// The first entry must be on the right sides.
	b.want(b.move("transfer", "alice", "bob", "1"), "refused")
	b.want(b.move("transfer", "issuer", "loans", "1"), "refused")
	b.want(b.move("transfer", "alice", "issuer", "1"), "refused")
	b.want(b.move("transfer", "issuer", "alice", "100"), "ok")

	// Spend exactly what is there, then one unit more. The same for a hold.
	over := b.move("transfer", "alice", "bob", "101")
	b.want(over, "refused")
	b.want(b.move("reserve", "alice", "bob", "101"), "refused")
	hold := b.move("reserve", "alice", "bob", "60")
	b.want(hold, "ok")
	b.want(b.move("transfer", "alice", "bob", "41"), "refused")
	b.want(b.move("transfer", "alice", "bob", "40"), "ok")
	// Bob cannot spend funds that are only held for him.
	b.want(b.move("transfer", "bob", "alice", "41"), "refused")
	// Nothing else is left, yet existing holds still resolve.
	b.want(b.move("transfer", "alice", "bob", "1"), "refused")
	b.want(b.resolve("partial", hold, "25"), "ok")
	second := b.move("reserve", "alice", "bob", "35")
	b.want(second, "ok")
	b.want(b.resolve("void", second, ""), "ok")
	third := b.move("reserve", "alice", "bob", "35")
	b.want(third, "ok")
	b.want(b.resolve("post", third, ""), "ok")
	b.rule(chartOf)

	// The issuer cannot take back more than it issued, posted or held.
	b.want(b.move("transfer", "loans", "alice", "50"), "ok")
	b.want(b.move("transfer", "alice", "loans", "50"), "ok")
	b.want(b.move("transfer", "bob", "loans", "1"), "refused")
	b.want(b.move("reserve", "bob", "loans", "1"), "refused")
	back := b.move("reserve", "bob", "issuer", "100")
	b.want(back, "ok")
	b.want(b.resolve("void", back, ""), "ok")

	// A refused leg takes the other one with it.
	pair := b.move("linked", "bob", "alice", "10")
	pair.SecondDebit, pair.SecondCredit, pair.SecondAmount = "alice", "bob", "11"
	b.want(pair, "refused")
	pair = b.move("linked", "bob", "alice", "101")
	pair.SecondDebit, pair.SecondCredit, pair.SecondAmount = "issuer", "bob", "5"
	b.want(pair, "refused")
	pair = b.move("linked", "bob", "alice", "10")
	pair.SecondDebit, pair.SecondCredit, pair.SecondAmount = "alice", "bob", "10"
	b.want(pair, "ok")

	// Retry, change and resolve a refused instruction.
	b.want(over, "refused")
	changed := over
	changed.Amount = "1"
	b.want(changed, "conflict")
	ghost := b.move("reserve", "alice", "bob", "9")
	b.want(ghost, "refused")
	for _, kind := range []string{"post", "void"} {
		b.want(b.resolve(kind, ghost, ""), "conflict")
	}
	b.want(b.resolve("partial", ghost, "3"), "conflict")

	// Stop after the refusal and before its record. Only the same instruction
	// can continue, and it stays refused even though funds have not changed.
	for _, lost := range []entry{b.move("transfer", "alice", "bob", "7"), func() entry {
		e := b.move("linked", "alice", "bob", "7")
		e.SecondDebit, e.SecondCredit, e.SecondAmount = "issuer", "bob", "5"
		return e
	}()} {
		if got := b.raw(b.host(db, lossy{st}), lost); got != "unknown" {
			t.Fatal("lost record", got)
		}
		b.want(b.move("transfer", "bob", "alice", "1"), "unknown")
		b.want(lost, "refused")
		b.want(lost, "refused")
	}

	// Stop after the engine accepted a linked pair and before its record. Only
	// the same instruction can continue. It is complete when the engine holds
	// both halves exactly, and unknown while that cannot be shown.
	both := b.move("linked", "bob", "alice", "1")
	both.SecondDebit, both.SecondCredit, both.SecondAmount = "alice", "bob", "1"
	if got := b.raw(b.host(db, lossy{st}), both); got != "unknown" {
		t.Fatal("lost pair record", got)
	}
	b.want(b.move("transfer", "bob", "alice", "1"), "unknown")
	for name, lookup := range map[string]func([]tb.Transfer) ([]tb.Transfer, error){
		"error":          func([]tb.Transfer) ([]tb.Transfer, error) { return nil, unknown },
		"none":           func([]tb.Transfer) ([]tb.Transfer, error) { return nil, nil },
		"first missing":  func(r []tb.Transfer) ([]tb.Transfer, error) { return r[1:], nil },
		"second missing": func(r []tb.Transfer) ([]tb.Transfer, error) { return r[:1], nil },
		"swapped":        func(r []tb.Transfer) ([]tb.Transfer, error) { return []tb.Transfer{r[1], r[0]}, nil },
		"another amount": func(r []tb.Transfer) ([]tb.Transfer, error) { r[1].Amount = tb.ToUint128(2); return r, nil },
		"another account": func(r []tb.Transfer) ([]tb.Transfer, error) {
			r[0].CreditAccountID = r[0].DebitAccountID
			return r, nil
		},
		"not linked":     func(r []tb.Transfer) ([]tb.Transfer, error) { r[0].Flags = 0; return r, nil },
		"no time":        func(r []tb.Transfer) ([]tb.Transfer, error) { r[0].Timestamp = 0; return r, nil },
		"times reversed": func(r []tb.Transfer) ([]tb.Transfer, error) { r[1].Timestamp = r[0].Timestamp; return r, nil },
	} {
		if got := b.raw(b.host(faulty{engine: db, lookup: lookup}, st), both); got != "unknown" {
			t.Fatal(name, got)
		}
	}
	b.want(both, "ok")
	b.want(both, "ok")
	altered := both
	altered.SecondAmount = "2"
	b.want(altered, "conflict")
	b.rule(chartOf)

	// An error, a short answer, an unlisted status and a found or unreadable
	// transfer are not refusals. Each stays unknown until an exact retry.
	status := func(s tb.CreateTransferStatus) func([]tb.CreateTransferResult) ([]tb.CreateTransferResult, error) {
		return func(r []tb.CreateTransferResult) ([]tb.CreateTransferResult, error) {
			r = slices.Clone(r)
			r[0].Status = s
			return r, nil
		}
	}
	for name, fault := range map[string]faulty{
		"error":    {results: func([]tb.CreateTransferResult) ([]tb.CreateTransferResult, error) { return nil, unknown }},
		"short":    {results: func([]tb.CreateTransferResult) ([]tb.CreateTransferResult, error) { return nil, nil }},
		"unlisted": {results: status(tb.TransferDebitAccountNotFound)},
		"linked":   {results: status(tb.TransferLinkedEventFailed)},
		"timeout":  {results: status(tb.TransferOverflowsTimeout)},
		"exists":   {lookup: func([]tb.Transfer) ([]tb.Transfer, error) { return []tb.Transfer{{}}, nil }},
		"lookup":   {lookup: func([]tb.Transfer) ([]tb.Transfer, error) { return nil, unknown }},
	} {
		fault.engine = db
		e := b.move("transfer", "alice", "bob", "7")
		if got := b.raw(b.host(fault, st), e); got != "unknown" {
			t.Fatal(name, got)
		}
		b.want(e, "refused")
	}
	b.rule(chartOf)

	// Two payments fit alone and not together. Exactly one posts.
	b.want(b.move("transfer", "bob", "alice", "10"), "ok")
	s := b.host(db, st)
	answers := make([]string, 2)
	rivals := []entry{b.move("transfer", "alice", "bob", "6"), b.move("transfer", "alice", "bob", "6")}
	var wg sync.WaitGroup
	for i := range rivals {
		wg.Add(1)
		go func() { defer wg.Done(); answers[i] = b.raw(s, rivals[i]) }()
	}
	wg.Wait()
	slices.Sort(answers)
	if !slices.Equal(answers, []string{"ok", "refused"}) {
		t.Fatal("race", answers)
	}
	b.want(b.move("transfer", "bob", "alice", "6"), "ok")

	// The statement and the refusals together list every request once.
	seen := map[string]int{}
	for _, path := range []string{"statements", "refusals"} {
		for next, end := 0, 0; next == 0 || next < end; {
			var page struct {
				Entries []struct {
					RequestID string
					Codes     []string
				}
				Next, End int
			}
			b.get(b.host(db, st), fmt.Sprintf("/%s?ledger=%d&offset=%d&end=%d", path, b.ledger, next, end), 200, &page)
			for _, e := range page.Entries {
				seen[e.RequestID]++
				if (len(e.Codes) > 0) != (path == "refusals") {
					t.Fatal(path, e)
				}
				if e.RequestID == over.Request && !slices.Equal(e.Codes, []string{"exceeds_credits"}) {
					t.Fatal(e)
				}
			}
			next, end = page.Next, page.End
			if end == 0 {
				break
			}
		}
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatal("listed", id, n)
		}
	}
	if seen[over.Request] != 1 || seen[ghost.Request] != 1 || seen[hold.Request] != 1 || seen[pair.Request] != 1 {
		t.Fatal("missing from pages")
	}

	mixture(b, steps)
	if len(b.reconciled()) != 4 {
		t.Fatal("chart")
	}

	// Reconciliation sees a missing flag and an account in minus.
	path := fmt.Sprintf("/reconciliation?ledger=%d", b.ledger)
	unflag := faulty{engine: db, accounts: func(a []tb.Account) []tb.Account { a[2].Flags = 0; return a }}
	if !strings.Contains(b.get(b.host(unflag, st), path, 409, nil), "mismatch") {
		t.Fatal("missing flag")
	}
}

// mixture predicts every answer from its own totals, not from the host.
func mixture(b *bench, steps int) {
	b.t.Helper()
	type side struct{ own, spent, held int64 }
	sides := map[string]*side{}
	for _, a := range b.reconciled() {
		var dp, cp, dr, cr int64
		if _, err := fmt.Sscan(a.DP+" "+a.CP+" "+a.DR+" "+a.CR, &dp, &cp, &dr, &cr); err != nil {
			b.t.Fatal(err)
		}
		if a.Normal == "credit" {
			sides[a.Account] = &side{cp, dp, dr}
		} else {
			sides[a.Account] = &side{dp, cp, cr}
		}
	}
	names := []string{"issuer", "loans", "alice", "bob"}
	// A debit adds to a debit-normal account and spends a credit-normal one.
	adds := func(name, entry string) bool { return chartOf[name] == entry }
	fits := func(name, entry string, n int64) bool {
		s := sides[name]
		return adds(name, entry) || s.spent+s.held+n <= s.own
	}
	post := func(name, entry string, n int64) {
		if adds(name, entry) {
			sides[name].own += n
		} else {
			sides[name].spent += n
		}
	}
	hold := func(name, entry string, n int64) {
		if !adds(name, entry) {
			sides[name].held += n
		}
	}
	type open struct {
		e entry
		n int64
	}
	var holds []open
	r := rand.New(rand.NewPCG(uint64(steps), 20261231))
	counts := map[string]int{}
	for i := range steps {
		x := r.Perm(4)
		d, c := names[x[0]], names[x[1]]
		n := r.Int64N(40) + 1
		want := "ok"
		var e entry
		switch kind := r.IntN(6); {
		case kind >= 4 && len(holds) > 0:
			k := r.IntN(len(holds))
			h := holds[k]
			holds = slices.Delete(holds, k, k+1)
			action := []string{"post", "void", "partial"}[r.IntN(3)]
			amount, taken := "", h.n
			if action == "partial" && h.n == 1 || action == "void" {
				action, taken = "void", 0
			} else if action == "partial" {
				taken = r.Int64N(h.n-1) + 1
				amount = fmt.Sprint(taken)
			}
			e = b.resolve(action, h.e, amount)
			hold(h.e.Debit, "debit", -h.n)
			hold(h.e.Credit, "credit", -h.n)
			post(h.e.Debit, "debit", taken)
			post(h.e.Credit, "credit", taken)
		case kind == 3:
			e = b.move("linked", d, c, fmt.Sprint(n))
			m := r.Int64N(40) + 1
			e.SecondDebit, e.SecondCredit, e.SecondAmount = names[x[2]], names[x[3]], fmt.Sprint(m)
			// The four accounts differ, so the legs do not affect each other.
			if fits(d, "debit", n) && fits(c, "credit", n) && fits(e.SecondDebit, "debit", m) && fits(e.SecondCredit, "credit", m) {
				post(d, "debit", n)
				post(c, "credit", n)
				post(e.SecondDebit, "debit", m)
				post(e.SecondCredit, "credit", m)
			} else {
				want = "refused"
			}
		case !fits(d, "debit", n) || !fits(c, "credit", n):
			e, want = b.move([]string{"transfer", "reserve"}[kind%2], d, c, fmt.Sprint(n)), "refused"
		case kind%2 == 0:
			e = b.move("transfer", d, c, fmt.Sprint(n))
			post(d, "debit", n)
			post(c, "credit", n)
		default:
			e = b.move("reserve", d, c, fmt.Sprint(n))
			hold(d, "debit", n)
			hold(c, "credit", n)
			holds = append(holds, open{e, n})
		}
		b.want(e, want)
		counts[want]++
		b.rule(chartOf)
		if i%10 == 9 || i == steps-1 {
			for _, a := range b.reconciled() {
				s, own, spent, held := sides[a.Account], a.CP, a.DP, a.DR
				if a.Normal == "debit" {
					own, spent, held = a.DP, a.CP, a.CR
				}
				if own != fmt.Sprint(s.own) || spent != fmt.Sprint(s.spent) || held != fmt.Sprint(s.held) {
					b.t.Fatalf("step %d %s: %+v, expected %+v", i, a.Account, a, *s)
				}
			}
		}
	}
	if counts["ok"] == 0 || counts["refused"] == 0 {
		b.t.Fatal("mixture does not cover both outcomes", counts)
	}
	b.t.Logf("%d steps: %d accepted, %d refused, every answer predicted", steps, counts["ok"], counts["refused"])
}

// The shipped host gives every answer that the mixture predicts.
func batchesNeverMinus(t *testing.T, st batch.Store, db engineAndHistory, ledger uint32, steps int) {
	s := batchHost(t, st, db)
	s.grants = map[[32]byte]grant{sha256.Sum256([]byte("all")): {"zeta", true, true, nil}}
	b := &bench{t: t, db: db, tenant: "zeta", ledger: ledger, next: s}
	b.open()
	b.want(b.move("transfer", "alice", "bob", "1"), "refused")
	b.want(b.move("transfer", "issuer", "alice", "100"), "ok")
	mixture(b, steps)
}

func TestBatchesNeverMinus(t *testing.T) {
	for steps := 60; steps < 72; steps++ {
		batchesNeverMinus(t, doubles.NewStore(), doubles.NewEngine(), 80011, steps)
	}
}

func TestNeverMinus(t *testing.T) {
	for steps := 60; steps < 72; steps++ {
		db := &strict{failed: map[tb.Uint128]bool{}}
		neverMinus(t, db, &memory{data: map[string]string{}}, "gamma", 80011, steps)
	}
}

// An account that an older host created has no flag and cannot gain one.
func older(b *bench, name, normal string) {
	b.t.Helper()
	j := journal{b.tenant, b.store}
	rows, err := j.load(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	e := entry{Kind: "account", Ledger: b.ledger, Request: "old-" + name, Account: name, Normal: normal}
	a := e.account(b.tenant)
	a.Flags = 0
	if _, err := b.db.CreateAccounts([]tb.Account{a}); err != nil {
		b.t.Fatal(err)
	}
	got, err := b.db.LookupAccounts([]tb.Uint128{a.ID})
	if err != nil || len(got) != 1 || got[0].Flags != 0 {
		b.t.Fatal("unprotected account", err)
	}
	intent, id, slot := e.keys(b.tenant, len(rows))
	if j.commit(b.t.Context(), intent, e.text(), id, slot) != nil || j.commit(b.t.Context(), key("done", intent, e.text()), fmt.Sprint(got[0].Timestamp)) != nil {
		b.t.Fatal("older record")
	}
}

// past records an accepted instruction exactly as an older host did.
func past(b *bench, e entry) {
	b.t.Helper()
	j := journal{b.tenant, b.store}
	rows, err := j.load(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	r, err := b.db.CreateTransfers([]tb.Transfer{e.transfer(b.tenant, rows)})
	if err != nil || r[0].Status != tb.TransferCreated {
		b.t.Fatal(err, r)
	}
	intent, id, slot := e.keys(b.tenant, len(rows))
	if j.commit(b.t.Context(), intent, e.text(), id, slot) != nil || j.commit(b.t.Context(), key("done", intent, e.text()), fmt.Sprint(r[0].Timestamp)) != nil {
		b.t.Fatal("older record")
	}
}
func olderAccounts(t *testing.T, db engine, st store, tenant string, ledger uint32) {
	b := &bench{t: t, db: db, store: st, tenant: tenant, ledger: ledger}
	b.want(entry{Kind: "ledger", Ledger: b.ledger, Request: "open", Asset: "GBP"}, "ok")
	older(b, "issuer", "debit")
	older(b, "alice", "credit")
	b.want(entry{Kind: "account", Ledger: b.ledger, Request: "new", Account: "bob", Normal: "credit"}, "ok")
	past(b, b.move("transfer", "issuer", "alice", "10"))
	hold := b.move("reserve", "issuer", "alice", "5")
	past(b, hold)
	if got := b.reconciled(); len(got) != 3 || got[1].CP != "10" || got[1].CR != "5" {
		t.Fatal(got)
	}
	b.want(b.move("transfer", "issuer", "alice", "1"), "conflict")
	b.want(b.move("reserve", "issuer", "bob", "1"), "conflict")
	b.want(entry{Kind: "account", Ledger: b.ledger, Request: "till", Account: "till", Normal: "debit"}, "ok")
	for _, second := range [][2]string{{"issuer", "bob"}, {"till", "alice"}} {
		pair := b.move("linked", "till", "bob", "1")
		pair.SecondDebit, pair.SecondCredit, pair.SecondAmount = second[0], second[1], "1"
		b.want(pair, "conflict")
		pair.Debit, pair.Credit, pair.SecondDebit, pair.SecondCredit = second[0], second[1], "till", "bob"
		b.want(pair, "conflict")
	}
	b.want(b.resolve("post", hold, ""), "ok")
	b.reconciled()
	// The journal agrees with the engine, and the account is in minus.
	past(b, b.move("transfer", "alice", "issuer", "16"))
	if !strings.Contains(b.get(b.host(db, st), fmt.Sprintf("/reconciliation?ledger=%d", b.ledger), 409, nil), "mismatch") {
		t.Fatal("minus passed")
	}
}
func TestOlderAccounts(t *testing.T) {
	olderAccounts(t, &strict{failed: map[tb.Uint128]bool{}}, &memory{data: map[string]string{}}, "delta", 80012)
}

// An older host stopped after creating the account and before recording it.
func TestUnprotectedLeftover(t *testing.T) {
	db := &strict{failed: map[tb.Uint128]bool{}}
	st := &memory{data: map[string]string{}}
	b := &bench{t: t, db: db, store: st, tenant: "delta", ledger: 80011}
	b.want(entry{Kind: "ledger", Ledger: b.ledger, Request: "open", Asset: "GBP"}, "ok")
	e := entry{Kind: "account", Ledger: b.ledger, Request: "a", Account: "alice", Normal: "credit"}
	a := e.account("delta")
	a.Flags = 0
	_, _ = db.CreateAccounts([]tb.Account{a})
	b.want(e, "ok")
	b.want(entry{Kind: "account", Ledger: b.ledger, Request: "i", Account: "issuer", Normal: "debit"}, "ok")
	b.want(b.move("transfer", "issuer", "alice", "1"), "conflict")
	// Any other difference is not explained and stays unknown.
	e = entry{Kind: "account", Ledger: b.ledger, Request: "b", Account: "bob", Normal: "credit"}
	a = e.account("delta")
	a.Code = 9
	_, _ = db.CreateAccounts([]tb.Account{a})
	b.want(e, "unknown")
}
func TestOverflowIsFinal(t *testing.T) {
	b := &bench{t: t, db: &strict{failed: map[tb.Uint128]bool{}}, store: &memory{data: map[string]string{}}, tenant: "gamma", ledger: 80011}
	overflow(b)
}
func overflow(b *bench) {
	b.open()
	most := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1)).String()
	b.want(b.move("transfer", "issuer", "alice", most), "ok")
	b.want(b.move("transfer", "issuer", "bob", "1"), "refused")
	b.want(b.move("transfer", "alice", "bob", "1"), "ok")
	b.reconciled()
}

// A transfer that appears for a refused instruction is a mismatch.
func TestRefusedTransferAppears(t *testing.T) {
	db := &strict{failed: map[tb.Uint128]bool{}}
	b := &bench{t: t, db: db, store: &memory{data: map[string]string{}}, tenant: "gamma", ledger: 80011}
	b.open()
	b.want(b.move("transfer", "issuer", "alice", "10"), "ok")
	e := b.move("transfer", "alice", "bob", "11")
	b.want(e, "refused")
	b.reconciled()
	row := e.transfer("gamma", nil)
	row.Timestamp = 5000
	db.transfers = append(db.transfers, row)
	if !strings.Contains(b.get(b.host(db, b.store), fmt.Sprintf("/reconciliation?ledger=%d", b.ledger), 409, nil), "mismatch") {
		t.Fatal("unnoticed")
	}
}

// A stored result that no refusal can produce makes the journal unusable.
func TestCorruptRefusal(t *testing.T) {
	st := &memory{data: map[string]string{}}
	b := &bench{t: t, db: &strict{failed: map[tb.Uint128]bool{}}, store: st, tenant: "gamma", ledger: 80011}
	b.open()
	e := b.move("transfer", "alice", "bob", "1")
	b.want(e, "refused")
	intent, _, _ := e.keys("gamma", 0)
	done := key("done", intent, e.text())
	good := st.data[done]
	for _, bad := range []string{"refused:", "refused:exists", "refused:exceeds_credits,linked_event_failed", "refused", "7,protected"} {
		st.data[done] = bad
		b.want(b.move("transfer", "issuer", "alice", "1"), "unknown")
	}
	st.data[done] = good
	b.want(b.move("transfer", "issuer", "alice", "1"), "ok")
	account := entry{Kind: "account", Ledger: b.ledger, Request: "open-bob", Account: "bob", Normal: "credit"}
	intent, _, _ = account.keys("gamma", 0)
	st.data[key("done", intent, account.text())] = "refused:exceeds_credits"
	b.want(b.move("transfer", "issuer", "alice", "1"), "unknown")
}

// Refused debits spend nothing of the hourly limit.
func TestRefusalLimit(t *testing.T) {
	now := time.Now()
	v := entry{Ledger: 90001, Kind: "transfer", Amount: "6"}
	if !within([]record{{entry: v, codes: "exceeds_credits"}}, v, now, "6") || within([]record{{entry: v, stamp: uint64(now.UnixNano())}}, v, now, "6") {
		t.Fatal("limit")
	}
	for text, ok := range map[string]bool{"exceeds_credits": true, "": false, "linked_event_failed": false, "exists": false, "exceeds_credits,exceeds_debits": false, "exceeds_credits,": false} {
		if recordable(text, false) != ok {
			t.Fatal(text)
		}
	}
	for text, ok := range map[string]bool{"linked_event_failed,exceeds_debits": true, "id_already_failed,linked_event_failed": true, "linked_event_failed,linked_event_failed": false, "exceeds_credits,exceeds_debits": false, "exceeds_credits": false, "linked_event_failed,exists": false} {
		if recordable(text, true) != ok {
			t.Fatal(text)
		}
	}
}

// twoBooks answers queries for one ledger at a time.
type twoBooks struct{ fake }

func (f *twoBooks) QueryAccounts(q tb.QueryFilter) (out []tb.Account, err error) {
	for _, a := range f.accounts {
		if a.Ledger == q.Ledger {
			out = append(out, a)
		}
	}
	return
}
func (f *twoBooks) QueryTransfers(q tb.QueryFilter) (out []tb.Transfer, err error) {
	for _, a := range f.transfers {
		if a.Ledger == q.Ledger {
			out = append(out, a)
		}
	}
	return
}
