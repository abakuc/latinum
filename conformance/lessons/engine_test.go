// These synthetic cases are original comparisons for the Latinum lesson
// contracts. They require a disposable engine in an isolated CI container.
package lessons

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

var exercise = flag.Bool("engine", false, "run isolated TigerBeetle comparisons")

func must[T any](v T, e error) T {
	if e != nil {
		panic(e)
	}
	return v
}
func require(ok bool, msg ...any) {
	if !ok {
		panic(fmt.Sprint(msg...))
	}
}
func id(n uint64) tb.Uint128 { return tb.ToUint128(n) }
func account(n uint64, ledger uint32, flags tb.AccountFlags) tb.Account {
	return tb.Account{ID: id(n), Ledger: ledger, Code: 1, Flags: flags.ToUint16()}
}
func plain(n uint64, ledger uint32) tb.Account { return account(n, ledger, tb.AccountFlags{}) }
func limited(n uint64, ledger uint32) tb.Account {
	return account(n, ledger, tb.AccountFlags{DebitsMustNotExceedCredits: true})
}
func tx(n, d, c, amount uint64, l uint32) tb.Transfer {
	return tb.Transfer{ID: id(n), DebitAccountID: id(d), CreditAccountID: id(c), Amount: id(amount), Ledger: l, Code: 1}
}
func flagged(tr tb.Transfer, f tb.TransferFlags) tb.Transfer { tr.Flags = f.ToUint16(); return tr }
func linked(tr tb.Transfer) tb.Transfer {
	f := tr.TransferFlags()
	f.Linked = true
	return flagged(tr, f)
}
func hold(tr tb.Transfer, seconds uint32) tb.Transfer {
	tr.Timeout = seconds
	return flagged(tr, tb.TransferFlags{Pending: true})
}
func resolve(n, pending, amount uint64, post bool) tb.Transfer {
	return flagged(tb.Transfer{ID: id(n), PendingID: id(pending), Amount: id(amount)}, tb.TransferFlags{PostPendingTransfer: post, VoidPendingTransfer: !post})
}

type session struct{ tb.Client }

func (c session) create(rows ...tb.Account) {
	results := must(c.CreateAccounts(rows))
	require(len(results) == len(rows), "account count")
	for _, r := range results {
		require(r.Status == tb.AccountCreated, r.Status)
	}
}
func (c session) expect(rows []tb.Transfer, want ...tb.CreateTransferStatus) {
	got := must(c.CreateTransfers(rows))
	require(len(got) == len(want), "result count")
	for i, r := range got {
		require(r.Status == want[i], "row ", i, " got ", r.Status, " want ", want[i])
	}
}
func (c session) post(rows ...tb.Transfer) {
	want := make([]tb.CreateTransferStatus, len(rows))
	for i := range want {
		want[i] = tb.TransferCreated
	}
	c.expect(rows, want...)
}
func (c session) totals(n, d, cr, dp, cp uint64) {
	a := must(c.LookupAccounts([]tb.Uint128{id(n)}))
	require(len(a) == 1 && a[0].ID == id(n) && a[0].DebitsPosted == id(d) && a[0].CreditsPosted == id(cr) && a[0].DebitsPending == id(dp) && a[0].CreditsPending == id(cp), "bad account totals ", n, " ", a)
}
func (c session) transfer(n uint64) tb.Transfer {
	rows := must(c.LookupTransfers([]tb.Uint128{id(n)}))
	require(len(rows) == 1 && rows[0].ID == id(n), "missing transfer ", n)
	return rows[0]
}
func (c session) absent(ns ...uint64) {
	var ids []tb.Uint128
	for _, n := range ns {
		ids = append(ids, id(n))
	}
	require(len(must(c.LookupTransfers(ids))) == 0, "unexpected effect ", ns)
}
func (c session) waitRelease(n uint64) { c.waitPending(n, 0) }
func (c session) waitPending(n, v uint64) {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if must(c.LookupAccounts([]tb.Uint128{id(n)}))[0].DebitsPending == id(v) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	panic("pending capacity did not return")
}

func TestLessons(t *testing.T) {
	if !*exercise {
		t.Skip("CI-only disposable engine")
	}
	if os.Getenv("LATINUM_ISOLATED") != "yes" {
		t.Fatal("missing isolated runner")
	}
	const engine = "/engine"
	const file = "/tmp/0_0.tigerbeetle"
	var c session
	run := func(number string, fn func()) {
		if !t.Run(number, func(t *testing.T) {
			defer func() {
				if err := recover(); err != nil {
					t.Fatal(err)
				}
			}()
			fn()
		}) {
			t.FailNow()
		}
	}
	run("000", func() {
		raw := must(os.ReadFile(engine))
		digest := fmt.Sprintf("%x", sha256.Sum256(raw))
		require(digest == os.Getenv("ENGINE_HASH"), "unexpected binary")
		raw[0] ^= 1
		require(fmt.Sprintf("%x", sha256.Sum256(raw)) != digest, "mutant binary")
		output := must(exec.Command(engine, "version").CombinedOutput())
		require(strings.Contains(string(output), "0.18.1"), string(output))
	})
	run("001", func() {
		format := func() *exec.Cmd {
			return exec.Command(engine, "format", "--cluster=0", "--replica=0", "--replica-count=1", "--development", file)
		}
		must(format().CombinedOutput())
		before := must(os.Stat(file))
		require(format().Run() != nil, "second format succeeded")
		after := must(os.Stat(file))
		require(os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime() == after.ModTime(), "data file changed")
	})
	run("002", func() {
		server := exec.Command(engine, "start", "--addresses=127.0.0.1:3000", "--development", file)
		server.Stderr = os.Stderr
		if err := server.Start(); err != nil {
			panic(err)
		}
		t.Cleanup(func() { _ = server.Process.Kill(); _ = server.Wait() })
		connect := func(cluster uint64) (tb.Client, error) {
			if cluster != 0 {
				return nil, errors.New("cluster mismatch")
			}
			return tb.NewClient(id(cluster), "127.0.0.1:3000")
		}
		_, err := connect(1)
		require(err != nil, "wrong cluster accepted by client")
		c = session{must(connect(0))}
		t.Cleanup(c.Close)
		require(c.Nop() == nil, "cluster readiness")
	})
	reference(c, run)
	basic(c, run)
	advanced(c, run)
}

func asset(name string) (uint32, bool) {
	v, ok := map[string]uint32{"GBP": 7, "EUR": 8}[name]
	return v, ok
}

func minor(s string) (uint64, error) {
	whole, frac, ok := strings.Cut(s, ".")
	if !ok || len(frac) != 2 || whole == "" {
		return 0, errors.New("scale")
	}
	return strconv.ParseUint(whole+frac, 10, 64)
}

func basic(c session, run func(string, func())) {
	run("003", func() {
		c.create(plain(31, 3))
		a := plain(31, 3)
		a.Code = 9
		require(must(c.CreateAccounts([]tb.Account{a}))[0].Status == tb.AccountExistsWithDifferentCode, "overwrite")
		require(must(c.LookupAccounts([]tb.Uint128{id(31)}))[0].Code == 1, "code drift")
	})
	run("004", func() {
		results := must(c.CreateAccounts([]tb.Account{plain(41, 4), plain(42, 4), plain(41, 4)}))
		require(len(results) == 3 && results[0].Status == tb.AccountCreated && results[1].Status == tb.AccountCreated && results[2].Status == tb.AccountExists, "unexpected batch")
	})
	run("005", func() {
		c.post(tx(51, 41, 42, 37, 4))
		c.expect([]tb.Transfer{tx(52, 41, 41, 37, 4)}, tb.TransferAccountsMustBeDifferent)
		c.totals(41, 37, 0, 0, 0)
		c.totals(42, 0, 37, 0, 0)
	})
	run("006", func() {
		c.create(plain(61, 5))
		c.expect([]tb.Transfer{tx(62, 41, 61, 37, 4)}, tb.TransferAccountsMustHaveTheSameLedger)
		c.absent(62)
		c.totals(41, 37, 0, 0, 0)
	})
	run("007", func() {
		gbp, _ := asset("GBP")
		eur, _ := asset("EUR")
		_, ok := asset("unknown")
		require(gbp != eur && !ok, "ambiguous asset mapping")
		c.create(plain(71, gbp), plain(72, gbp), plain(73, eur), plain(74, eur))
		c.post(tx(71, 71, 72, 1, gbp), tx(72, 73, 74, 2, eur))
	})
	run("008", func() {
		c.expect([]tb.Transfer{tx(81, 71, 72, 3, 7), tx(82, 71, 73, 1, 7)}, tb.TransferCreated, tb.TransferAccountsMustHaveTheSameLedger)
		c.absent(82)
		c.totals(71, 4, 0, 0, 0)
	})
	run("009", func() {
		// The typed API has no mixed batch. Check the client boundary explicitly.
		batch := func(events ...any) bool {
			var rows []tb.Account
			for _, ev := range events {
				a, ok := ev.(tb.Account)
				if !ok {
					return false
				}
				rows = append(rows, a)
			}
			c.create(rows...)
			return true
		}
		require(!batch(plain(91, 9), tx(91, 91, 92, 1, 9)), "mixed batch")
		require(len(must(c.LookupAccounts([]tb.Uint128{id(91)}))) == 0, "partial write")
		require(batch(plain(91, 9), plain(92, 9)), "account batch")
		c.post(tx(91, 91, 92, 1, 9))
	})
	run("010", func() {
		// Probe this SDK and replica with zero IDs so the search cannot
		// allocate accounts. Query limits need not equal write limits.
		probe := make([]tb.Account, 16384)
		lo, hi := 0, len(probe)
		for lo+1 < hi {
			mid := (lo + hi) / 2
			results, err := c.CreateAccounts(probe[:mid])
			if errors.Is(err, tb.ErrTooMuchData) {
				hi = mid
				continue
			}
			require(err == nil && len(results) == mid, "capacity probe ", err)
			for _, r := range results {
				require(r.Status == tb.AccountIDMustNotBeZero, r.Status)
			}
			lo = mid
		}
		require(lo > 0 && hi < len(probe), "unbounded capacity probe")
		capacity := lo
		fmt.Println("CreateAccounts capacity", capacity)
		a := make([]tb.Account, capacity+1)
		for i := range a {
			a[i] = plain(100000+uint64(i), 10)
		}
		_, err := c.CreateAccounts(a)
		require(errors.Is(err, tb.ErrTooMuchData), "batch limit ", err)
		c.create(a[:capacity]...)
		c.create(a[capacity:]...)
		c.totals(100000+uint64(capacity), 0, 0, 0, 0)
	})
	run("011", func() {
		tr := tx(111, 91, 92, 5, 9)
		c.post(tr)
		changed := tr
		changed.Amount = id(6)
		c.expect([]tb.Transfer{tr, changed}, tb.TransferExists, tb.TransferExistsWithDifferentAmount)
		c.totals(91, 6, 0, 0, 0)
		require(c.transfer(111).Amount == id(5), "amount drift")
	})
	run("012", func() {
		c.create(plain(121, 12), account(122, 12, tb.AccountFlags{History: true, DebitsMustNotExceedCredits: true}))
		c.post(tx(121, 121, 122, 80, 12), tx(122, 122, 121, 13, 12))
		c.totals(122, 13, 80, 0, 0)
	})
	run("013", func() {
		a := must(c.LookupAccounts([]tb.Uint128{id(55555), id(122)}))
		require(len(a) == 1 && a[0].ID == id(122), "lookup identity")
	})
	run("014", func() {
		f := tb.AccountFilter{AccountID: id(122), Limit: 5, Flags: tb.AccountFilterFlags{Debits: true, Credits: true}.ToUint32()}
		balances := must(c.GetAccountBalances(f))
		require(len(balances) == 2 && balances[0].CreditsPosted == id(80) && balances[0].DebitsPosted == id(0) && balances[1].DebitsPosted == id(13) && balances[0].Timestamp < balances[1].Timestamp, "history")
		f.AccountID = id(121)
		require(len(must(c.GetAccountBalances(f))) == 0, "unexpected history")
	})
	run("015", func() {
		c.post(tx(151, 91, 92, 1, 9))
		rows := must(c.QueryTransfers(tb.QueryFilter{Ledger: 12, TimestampMin: c.transfer(121).Timestamp + 1, Limit: 10}))
		require(len(rows) == 1 && rows[0].ID == id(122), "query scope")
	})
	run("016", func() {
		c.post(tx(161, 122, 121, 67, 12))
		c.expect([]tb.Transfer{tx(162, 122, 121, 1, 12)}, tb.TransferExceedsCredits)
		c.totals(122, 80, 80, 0, 0)
	})
	run("017", func() {
		value := must(minor("7.04"))
		_, e := minor("7.041")
		require(value == 704 && e != nil, "scale")
		c.post(tx(171, 91, 92, value, 9))
		require(c.transfer(171).Amount == id(704), "minor units")
	})
	run("018", func() {
		classify := func(key string) uint16 { return map[string]uint16{"cash": 1, "fee": 2}[key] }
		require(classify("unknown") == 0, "classification")
		tr := tx(181, 91, 92, 1, 9)
		tr.Code = classify("fee")
		c.post(tr)
		require(c.transfer(181).Code == 2, "code")
	})
	run("019", func() {
		tr := tx(191, 91, 92, 1, 9)
		tr.Timestamp = 1
		c.expect([]tb.Transfer{tr}, tb.TransferTimestampMustBeZero)
		c.absent(191)
		require(c.transfer(181).Timestamp > c.transfer(171).Timestamp, "timestamp order")
	})
	run("020", func() {
		tr := tx(201, 91, 92, 1, 9)
		tr.UserData128 = must(tb.HexStringToUint128("10000000000000009"))
		c.post(tr)
		got := c.transfer(201)
		require(got.UserData128 == tr.UserData128 && got.UserData128 != id(9), "truncation")
	})
}

func TestCoverage(t *testing.T) {
	file := must(os.ReadFile("../tigerlings.json"))
	var cases []struct{ Exercises []string }
	if err := json.Unmarshal(file, &cases); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, row := range cases {
		for _, n := range row.Exercises {
			ids[n] = true
		}
	}
	for i := 0; i < 34; i++ {
		if !ids[fmt.Sprintf("%03d", i)] {
			t.Fatal(i)
		}
	}
	if len(ids) != 34 {
		t.Fatal(ids)
	}
}
