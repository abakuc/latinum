package lessons

import (
	"encoding/json"
	"fmt"
	tb "github.com/tigerbeetle/tigerbeetle-go"
	"os"
	"testing"
)

type status struct {
	Name  string
	Value uint32
}

func inventory(path string) map[string]map[string]status {
	var all map[string]map[string]status
	if err := json.Unmarshal(must(os.ReadFile(path)), &all); err != nil {
		panic(err)
	}
	require(len(all["create_accounts"]) == 27 && len(all["create_transfers"]) == 68, "status inventory size")
	return all
}
func TestReferenceInventory(t *testing.T) {
	for op, rows := range inventory("../statuses.json") {
		seen := map[uint32]bool{}
		for name, r := range rows {
			label := tb.CreateAccountStatus(r.Value).String()
			if op == "create_transfers" {
				label = tb.CreateTransferStatus(r.Value).String()
			}
			if seen[r.Value] || label != r.Name {
				t.Fatal(name, label, r)
			}
			seen[r.Value] = true
		}
	}
}

// Status coverage is recorded only after comparing the actual row in position.
type comparison struct {
	session
	seen map[string]bool
}

func (c comparison) accounts(rows []tb.Account, want ...tb.CreateAccountStatus) uint64 {
	res := must(c.CreateAccounts(rows))
	require(len(res) == len(want) && len(want) == len(rows), "account result count")
	for i, v := range res {
		require(v.Status == want[i] && v.Timestamp > 0, "account ", rows[i].ID, " got ", v.Status, " want ", want[i], " time ", v.Timestamp)
		c.seen[v.Status.String()] = true
	}
	return res[0].Timestamp
}
func (c comparison) transfers(rows []tb.Transfer, want ...tb.CreateTransferStatus) uint64 {
	res := must(c.CreateTransfers(rows))
	require(len(res) == len(want) && len(want) == len(rows), "transfer result count")
	for i, v := range res {
		require(v.Status == want[i] && v.Timestamp > 0, "transfer ", rows[i].ID, " got ", v.Status, " want ", want[i], " time ", v.Timestamp)
		c.seen[v.Status.String()] = true
	}
	return res[0].Timestamp
}
func (c comparison) a(row tb.Account, want tb.CreateAccountStatus) uint64 {
	return c.accounts([]tb.Account{row}, want)
}
func (c comparison) t(row tb.Transfer, want tb.CreateTransferStatus) uint64 {
	return c.transfers([]tb.Transfer{row}, want)
}

var maximum = must(tb.HexStringToUint128("ffffffffffffffffffffffffffffffff"))

func reference(s session, run func(string, func())) {
	c := comparison{s, map[string]bool{}}
	run("imports", c.imports)
	run("flags", c.flags)
	run("validation", c.validation)
	run("pending", c.pending)
	run("overflow", c.overflow)
	run("recipes", c.recipes)
	run("reads", c.reads)
	run("results", func() {
		for _, rows := range inventory("/statuses.json") {
			for name, r := range rows {
				if name != "overflows_timeout" {
					require(c.seen[r.Name], "unobserved ", r.Name)
				}
			}
		}
		require(len(c.seen) == 94, "expected 94 reachable statuses")
		fmt.Println("94 observed results, overflows_timeout checked arithmetically")
	})
}

func (c comparison) imports() {
	a := func(n, stamp uint64) tb.Account {
		row := account(n, 40, tb.AccountFlags{Imported: true})
		row.Timestamp = stamp
		return row
	}
	tr := func(n, stamp uint64) tb.Transfer {
		row := flagged(tx(n, 4001, 4002, 1, 40), tb.TransferFlags{Imported: true})
		row.Timestamp = stamp
		return row
	}
	// Keep the cluster free of ordinary writes until historical inputs finish.
	c.accounts([]tb.Account{a(4001, 100), plain(4002, 40)}, tb.AccountCreated, tb.AccountImportedEventExpected)
	c.accounts([]tb.Account{plain(0, 40), a(4002, 200)}, tb.AccountIDMustNotBeZero, tb.AccountImportedEventNotExpected)
	require(c.a(a(4002, 200), tb.AccountCreated) == 200, "import time")
	c.a(a(4003, 0), tb.AccountImportedEventTimestampOutOfRange)
	c.a(a(4004, 1<<62), tb.AccountImportedEventTimestampMustNotAdvance)
	c.a(a(4005, 99), tb.AccountImportedEventTimestampMustNotRegress)
	c.t(tr(4001, 50), tb.TransferImportedEventTimestampMustPostdateDebitAccount)
	c.t(tr(4002, 150), tb.TransferImportedEventTimestampMustPostdateCreditAccount)
	c.t(tr(4003, 0), tb.TransferImportedEventTimestampOutOfRange)
	c.t(tr(4004, 1<<62), tb.TransferImportedEventTimestampMustNotAdvance)
	hold := tr(4005, 300)
	hold.Flags = tb.TransferFlags{Pending: true, Imported: true}.ToUint16()
	hold.Timeout = 1
	c.t(hold, tb.TransferImportedEventTimeoutMustBeZero)
	require(c.transfers([]tb.Transfer{tr(4006, 350), tx(4007, 4001, 4002, 1, 40)}, tb.TransferCreated, tb.TransferImportedEventExpected) == 350, "imported timestamp")
	c.transfers([]tb.Transfer{tx(0, 4001, 4002, 1, 40), tr(4007, 400)}, tb.TransferIDMustNotBeZero, tb.TransferImportedEventNotExpected)
	c.t(tr(4008, 349), tb.TransferImportedEventTimestampMustNotRegress)
	require(c.t(tr(4006, 350), tb.TransferExists) == 350, "historical retry")
	c.totals(4001, 1, 0, 0, 0)
}

func (c comparison) flags() {
	// Use fresh counterparties for each mask so closures cannot affect neighbours.
	// Process all imports first. Each linked row gets a valid terminal sibling.
	for _, historical := range []bool{true, false} {
		var stamp uint64 = 1000
		for bits := uint16(0); bits < 64; bits++ {
			f := tb.Account{Flags: bits}.AccountFlags()
			if f.Imported != historical {
				continue
			}
			require(f.ToUint16() == bits, "account encoding")
			n := uint64(bits)*2 + 5000
			x, y := plain(n, 50), plain(n+1, 50)
			x.Flags = bits
			if historical {
				x.Timestamp = stamp
				y.Timestamp = stamp + 1
				y.Flags = 16
				stamp += 2
			}
			want, tail := tb.AccountCreated, tb.AccountCreated
			if bits&6 == 6 {
				want, tail = tb.AccountFlagsAreMutuallyExclusive, tb.AccountLinkedEventFailed
			}
			if f.Linked {
				c.accounts([]tb.Account{x, y}, want, tail)
			} else {
				c.a(x, want)
			}
		}
		for bits := uint16(0); bits < 512; bits++ {
			f := tb.Transfer{Flags: bits}.TransferFlags()
			if f.Imported != historical {
				continue
			}
			require(f.ToUint16() == bits, "transfer encoding")
			n := uint64(bits)*4 + 6000
			x, y := plain(n, 60), plain(n+1, 60)
			if historical {
				x.Timestamp = stamp
				y.Timestamp = stamp + 1
				x.Flags = 16
				y.Flags = 16
				stamp += 2
			}
			c.create(x, y)
			row := tx(n, n, n+1, 1, 60)
			row.Flags = bits
			tail := tx(n+1, 4001, 4002, 0, 40)
			if historical {
				row.Timestamp = stamp + 1
				tail.Timestamp = stamp + 2
				tail.Flags = 256
			}
			want := tb.TransferCreated
			// Resolution cannot also be pending, balancing or closing.
			post, void := bits&4 != 0, bits&8 != 0
			switch {
			case post || void:
				if (post && void) || bits&(2|16|32|64|128) != 0 {
					want = tb.TransferFlagsAreMutuallyExclusive
				} else {
					p := hold(tx(n+2, n, n+1, 1, 60), 0)
					if historical {
						p.Flags |= 256
						p.Timestamp = stamp
					}
					c.t(p, tb.TransferCreated)
					row.PendingID = p.ID
				}
			case bits&(64|128) != 0 && bits&2 == 0:
				want = tb.TransferClosingTransferMustBePending
			}
			if f.Linked {
				end := tb.TransferCreated
				if want != tb.TransferCreated {
					end = tb.TransferLinkedEventFailed
				}
				c.transfers([]tb.Transfer{row, tail}, want, end)
			} else {
				c.t(row, want)
			}
			if historical {
				stamp += 3
			}
		}
	}
	fmt.Println("64 account masks and 512 transfer masks compared")
}

func (c comparison) validation() {
	a := plain(9000, 90)
	at := c.a(a, tb.AccountCreated)
	require(c.a(a, tb.AccountExists) == at, "account duplicate timestamp")
	for _, tc := range []struct {
		change   func(*tb.Account)
		status   tb.CreateAccountStatus
		existing bool
	}{
		{func(x *tb.Account) { x.Timestamp = 1 }, tb.AccountTimestampMustBeZero, false},
		{func(x *tb.Account) { x.Reserved = 1 }, tb.AccountReservedField, false},
		{func(x *tb.Account) { x.Flags = 1 << 15 }, tb.AccountReservedFlag, false},
		{func(x *tb.Account) { x.ID = maximum }, tb.AccountIDMustNotBeIntMax, false},
		{func(x *tb.Account) { x.Flags = 8 }, tb.AccountExistsWithDifferentFlags, true},
		{func(x *tb.Account) { x.UserData128 = id(1) }, tb.AccountExistsWithDifferentUserData128, true},
		{func(x *tb.Account) { x.UserData64 = 1 }, tb.AccountExistsWithDifferentUserData64, true},
		{func(x *tb.Account) { x.UserData32 = 1 }, tb.AccountExistsWithDifferentUserData32, true},
		{func(x *tb.Account) { x.Ledger++ }, tb.AccountExistsWithDifferentLedger, true},
		{func(x *tb.Account) { x.Code++ }, tb.AccountExistsWithDifferentCode, true},
		{func(x *tb.Account) { x.DebitsPending = id(1) }, tb.AccountDebitsPendingMustBeZero, false},
		{func(x *tb.Account) { x.DebitsPosted = id(1) }, tb.AccountDebitsPostedMustBeZero, false},
		{func(x *tb.Account) { x.CreditsPending = id(1) }, tb.AccountCreditsPendingMustBeZero, false},
		{func(x *tb.Account) { x.CreditsPosted = id(1) }, tb.AccountCreditsPostedMustBeZero, false},
		{func(x *tb.Account) { x.Ledger = 0 }, tb.AccountLedgerMustNotBeZero, false},
		{func(x *tb.Account) { x.Code = 0 }, tb.AccountCodeMustNotBeZero, false},
		{func(x *tb.Account) { x.Flags = 1 }, tb.AccountLinkedEventChainOpen, false},
	} {
		x := a
		if !tc.existing {
			x.ID = id(9001)
		}
		tc.change(&x)
		c.a(x, tc.status)
	}
	c.create(plain(9001, 90), plain(9002, 90))
	original := tx(9000, 9000, 9001, 0, 90)
	ts := c.t(original, tb.TransferCreated)
	require(c.t(original, tb.TransferExists) == ts && c.transfer(9000).Amount == id(0), "zero value retry")
	for i, tc := range []struct {
		change   func(*tb.Transfer)
		status   tb.CreateTransferStatus
		existing bool
	}{
		{func(x *tb.Transfer) { x.Timestamp = 1 }, tb.TransferTimestampMustBeZero, false},
		{func(x *tb.Transfer) { x.Flags = 1 << 15 }, tb.TransferReservedFlag, false},
		{func(x *tb.Transfer) { x.ID = maximum }, tb.TransferIDMustNotBeIntMax, false},
		{func(x *tb.Transfer) { x.Flags = 2 }, tb.TransferExistsWithDifferentFlags, true},
		{func(x *tb.Transfer) { x.PendingID = id(1) }, tb.TransferExistsWithDifferentPendingID, true},
		{func(x *tb.Transfer) { x.Timeout = 1 }, tb.TransferExistsWithDifferentTimeout, true},
		{func(x *tb.Transfer) { x.DebitAccountID = id(9002) }, tb.TransferExistsWithDifferentDebitAccountID, true},
		{func(x *tb.Transfer) { x.CreditAccountID = id(9002) }, tb.TransferExistsWithDifferentCreditAccountID, true},
		{func(x *tb.Transfer) { x.Amount = id(2) }, tb.TransferExistsWithDifferentAmount, true},
		{func(x *tb.Transfer) { x.UserData128 = id(1) }, tb.TransferExistsWithDifferentUserData128, true},
		{func(x *tb.Transfer) { x.UserData64 = 1 }, tb.TransferExistsWithDifferentUserData64, true},
		{func(x *tb.Transfer) { x.UserData32 = 1 }, tb.TransferExistsWithDifferentUserData32, true},
		{func(x *tb.Transfer) { x.Ledger++ }, tb.TransferExistsWithDifferentLedger, true},
		{func(x *tb.Transfer) { x.Code++ }, tb.TransferExistsWithDifferentCode, true},
		{func(x *tb.Transfer) { x.DebitAccountID = id(0) }, tb.TransferDebitAccountIDMustNotBeZero, false},
		{func(x *tb.Transfer) { x.DebitAccountID = maximum }, tb.TransferDebitAccountIDMustNotBeIntMax, false},
		{func(x *tb.Transfer) { x.CreditAccountID = id(0) }, tb.TransferCreditAccountIDMustNotBeZero, false},
		{func(x *tb.Transfer) { x.CreditAccountID = maximum }, tb.TransferCreditAccountIDMustNotBeIntMax, false},
		{func(x *tb.Transfer) { x.CreditAccountID = x.DebitAccountID }, tb.TransferAccountsMustBeDifferent, false},
		{func(x *tb.Transfer) { x.PendingID = id(3) }, tb.TransferPendingIDMustBeZero, false},
		{func(x *tb.Transfer) { x.Timeout = 1 }, tb.TransferTimeoutReservedForPendingTransfer, false},
		{func(x *tb.Transfer) { x.Ledger = 0 }, tb.TransferLedgerMustNotBeZero, false},
		{func(x *tb.Transfer) { x.Code = 0 }, tb.TransferCodeMustNotBeZero, false},
		{func(x *tb.Transfer) { x.CreditAccountID = id(3999) }, tb.TransferCreditAccountNotFound, false},
		{func(x *tb.Transfer) { x.CreditAccountID = id(4001) }, tb.TransferAccountsMustHaveTheSameLedger, false},
		{func(x *tb.Transfer) { x.Ledger++ }, tb.TransferTransferMustHaveTheSameLedgerAsAccounts, false},
		{func(x *tb.Transfer) { x.Flags = 1 }, tb.TransferLinkedEventChainOpen, false},
	} {
		x := original
		if !tc.existing {
			x.ID = id(9001 + uint64(i))
		}
		tc.change(&x)
		c.t(x, tc.status)
	}
	failed := tx(9090, 9090, 9001, 1, 90)
	c.t(failed, tb.TransferDebitAccountNotFound)
	c.create(plain(9090, 90))
	c.t(failed, tb.TransferIDAlreadyFailed)
	c.absent(9090)
	c.totals(9000, 0, 0, 0, 0)
}
