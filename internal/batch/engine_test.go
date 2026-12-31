package batch

import (
	"cmp"
	"context"
	"errors"
	"math/big"
	"slices"
	"sync"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// shelf is an in-memory store. fail is asked before and after every call, so
// that a call can be lost before or after it took effect.
type shelf struct {
	mu    sync.Mutex
	data  map[string]string
	gets  int
	puts  int
	fault *fault
}

// fault loses one call, counted over the store and the engine together.
type fault struct {
	mu    sync.Mutex
	at    int
	after bool
	calls int
	fired bool
}

var lost = errors.New("lost")

func (f *fault) around(work func()) error {
	if f == nil {
		work()
		return nil
	}
	f.mu.Lock()
	f.calls++
	hit := f.calls == f.at
	f.fired = f.fired || hit
	f.mu.Unlock()
	if hit && !f.after {
		return lost
	}
	work()
	if hit {
		return lost
	}
	return nil
}

func newShelf() *shelf { return &shelf{data: map[string]string{}} }

func (s *shelf) Get(_ context.Context, k string) (v string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets++
	err = s.fault.around(func() { v = s.data[k] })
	return
}
func (s *shelf) Create(_ context.Context, k, value string) (v string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.puts++
	err = s.fault.around(func() {
		if s.data[k] == "" {
			s.data[k] = value
		}
		v = s.data[k]
	})
	return
}

// double follows the documented rules of the engine for the fields used here.
// TestEngine runs the same cases on the real one.
type double struct {
	mu        sync.Mutex
	accounts  map[tb.Uint128]*tb.Account
	transfers map[tb.Uint128]tb.Transfer
	order     []tb.Uint128
	history   map[tb.Uint128][]tb.AccountBalance
	failed    map[tb.Uint128]bool
	resolved  map[tb.Uint128]tb.CreateTransferStatus
	clock     uint64
	requests  int
	fault     *fault
}

func newDouble() *double {
	return &double{history: map[tb.Uint128][]tb.AccountBalance{}, accounts: map[tb.Uint128]*tb.Account{}, transfers: map[tb.Uint128]tb.Transfer{}, failed: map[tb.Uint128]bool{},
		resolved: map[tb.Uint128]tb.CreateTransferStatus{}, clock: uint64(time.Now().UnixNano())}
}
func (d *double) enter(work func()) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.requests++
	return d.fault.around(work)
}
func (d *double) CreateAccounts(rows []tb.Account) (out []tb.CreateAccountResult, err error) {
	err = d.enter(func() {
		for _, a := range rows {
			if old := d.accounts[a.ID]; old != nil {
				out = append(out, tb.CreateAccountResult{Status: tb.AccountExists, Timestamp: old.Timestamp})
				continue
			}
			d.clock++
			a.Timestamp = d.clock
			d.accounts[a.ID] = &a
			out = append(out, tb.CreateAccountResult{Status: tb.AccountCreated, Timestamp: a.Timestamp})
		}
	})
	return
}
func (d *double) LookupAccounts(ids []tb.Uint128) (out []tb.Account, err error) {
	err = d.enter(func() {
		for _, id := range ids {
			if a := d.accounts[id]; a != nil {
				out = append(out, *a)
			}
		}
	})
	return
}
func (d *double) LookupTransfers(ids []tb.Uint128) (out []tb.Transfer, err error) {
	err = d.enter(func() {
		for _, id := range ids {
			if t, ok := d.transfers[id]; ok {
				out = append(out, t)
			}
		}
	})
	return
}
func (d *double) QueryTransfers(q tb.QueryFilter) (out []tb.Transfer, err error) {
	err = d.enter(func() {
		order := slices.Clone(d.order)
		if q.QueryFilterFlags().Reversed {
			slices.Reverse(order)
		}
		for _, id := range order {
			if t := d.transfers[id]; t.Ledger == q.Ledger && t.Timestamp >= q.TimestampMin && (q.TimestampMax == 0 || t.Timestamp <= q.TimestampMax) && len(out) < int(q.Limit) {
				out = append(out, t)
			}
		}
	})
	return
}
func (d *double) QueryAccounts(q tb.QueryFilter) (out []tb.Account, err error) {
	err = d.enter(func() {
		for _, a := range d.accounts {
			if a.Ledger == q.Ledger && a.Timestamp >= q.TimestampMin && a.Timestamp <= q.TimestampMax {
				out = append(out, *a)
			}
		}
		slices.SortFunc(out, func(a, b tb.Account) int { return cmp.Compare(a.Timestamp, b.Timestamp) })
		out = out[:min(len(out), int(q.Limit))]
	})
	return
}
func (d *double) GetAccountBalances(q tb.AccountFilter) (out []tb.AccountBalance, err error) {
	err = d.enter(func() {
		for _, b := range slices.Backward(d.history[q.AccountID]) {
			if b.Timestamp <= q.TimestampMax && len(out) < int(q.Limit) {
				out = append(out, b)
			}
		}
	})
	return
}

func plus(x *tb.Uint128, n tb.Uint128, sign int64) {
	v := n.BigInt()
	v.Mul(v, big.NewInt(sign))
	*x = tb.BigIntToUint128(v.Add(v, x.BigInt()))
}

func (d *double) one(t tb.Transfer) tb.CreateTransferStatus {
	if old, ok := d.transfers[t.ID]; ok {
		t.Timestamp = old.Timestamp
		if old != t {
			return tb.TransferExistsWithDifferentFlags
		}
		return tb.TransferExists
	}
	if d.failed[t.ID] {
		return tb.TransferIDAlreadyFailed
	}
	debit, credit := d.accounts[t.DebitAccountID], d.accounts[t.CreditAccountID]
	if debit == nil {
		return tb.TransferDebitAccountNotFound
	}
	if credit == nil {
		return tb.TransferCreditAccountNotFound
	}
	flags := t.TransferFlags()
	if flags.PostPendingTransfer || flags.VoidPendingTransfer {
		if s, ok := d.resolved[t.PendingID]; ok {
			return s
		}
		hold := d.transfers[t.PendingID]
		plus(&debit.DebitsPending, hold.Amount, -1)
		plus(&credit.CreditsPending, hold.Amount, -1)
		d.resolved[t.PendingID] = tb.TransferPendingTransferAlreadyVoided
		if flags.PostPendingTransfer {
			d.resolved[t.PendingID] = tb.TransferPendingTransferAlreadyPosted
			plus(&debit.DebitsPosted, t.Amount, 1)
			plus(&credit.CreditsPosted, t.Amount, 1)
		}
	} else {
		over := func(own, spent, held tb.Uint128) bool {
			v := t.Amount.BigInt()
			v.Add(v, spent.BigInt())
			return v.Add(v, held.BigInt()).Cmp(own.BigInt()) > 0
		}
		if debit.AccountFlags().DebitsMustNotExceedCredits && over(debit.CreditsPosted, debit.DebitsPosted, debit.DebitsPending) {
			return tb.TransferExceedsCredits
		}
		if credit.AccountFlags().CreditsMustNotExceedDebits && over(credit.DebitsPosted, credit.CreditsPosted, credit.CreditsPending) {
			return tb.TransferExceedsDebits
		}
		if flags.Pending {
			plus(&debit.DebitsPending, t.Amount, 1)
			plus(&credit.CreditsPending, t.Amount, 1)
		} else {
			plus(&debit.DebitsPosted, t.Amount, 1)
			plus(&credit.CreditsPosted, t.Amount, 1)
		}
	}
	d.clock++
	t.Timestamp = d.clock
	d.transfers[t.ID] = t
	d.order = append(d.order, t.ID)
	for _, a := range []*tb.Account{debit, credit} {
		d.history[a.ID] = append(d.history[a.ID], tb.AccountBalance{DebitsPending: a.DebitsPending, DebitsPosted: a.DebitsPosted,
			CreditsPending: a.CreditsPending, CreditsPosted: a.CreditsPosted, Timestamp: t.Timestamp})
	}
	return tb.TransferCreated
}

func (d *double) CreateTransfers(rows []tb.Transfer) (out []tb.CreateTransferResult, err error) {
	err = d.enter(func() {
		out = make([]tb.CreateTransferResult, len(rows))
		for i := 0; i < len(rows); i++ {
			if !rows[i].TransferFlags().Linked {
				d.answer(&out[i], rows[i], d.one(rows[i]))
				continue
			}
			// Pairs only. The first half is undone if the second fails.
			pair := rows[i : i+2]
			before := map[tb.Uint128]tb.Account{}
			for _, t := range pair {
				for _, id := range []tb.Uint128{t.DebitAccountID, t.CreditAccountID} {
					if a := d.accounts[id]; a != nil {
						before[id] = *a
					}
				}
			}
			first := d.one(pair[0])
			second := tb.TransferLinkedEventFailed
			if first == tb.TransferCreated {
				if second = d.one(pair[1]); second != tb.TransferCreated {
					first = tb.TransferLinkedEventFailed
					delete(d.transfers, pair[0].ID)
					d.order = d.order[:len(d.order)-1]
					for id, a := range before {
						*d.accounts[id] = a
						if h := d.history[id]; len(h) > 0 && h[len(h)-1].Timestamp == d.clock {
							d.history[id] = h[:len(h)-1]
						}
					}
				}
			}
			d.answer(&out[i], pair[0], first)
			d.answer(&out[i+1], pair[1], second)
			i++
		}
	})
	return
}
func (d *double) answer(out *tb.CreateTransferResult, t tb.Transfer, s tb.CreateTransferStatus) {
	switch s {
	case tb.TransferExceedsCredits, tb.TransferExceedsDebits, tb.TransferDebitAccountNotFound, tb.TransferCreditAccountNotFound:
		d.failed[t.ID] = true
	}
	*out = tb.CreateTransferResult{Status: s, Timestamp: d.clock}
	if s == tb.TransferCreated || s == tb.TransferExists {
		out.Timestamp = d.transfers[t.ID].Timestamp
	}
}
