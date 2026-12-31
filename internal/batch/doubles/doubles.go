// Package doubles has an in-memory store and engine for tests. The shared cases
// also run on the real ones.
package doubles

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

// Store is an in-memory store. fail is asked before and after every call, so
// that a call can be lost before or after it took effect.
type Store struct {
	mu    sync.Mutex
	Data  map[string]string
	Gets  int
	Puts  int
	Fault *Fault
}

// Fault loses one call, counted over the store and the engine together.
type Fault struct {
	mu    sync.Mutex
	At    int
	After bool
	Calls int
	Fired bool
}

var lost = errors.New("lost")

func (f *Fault) Around(work func()) error {
	if f == nil {
		work()
		return nil
	}
	f.mu.Lock()
	f.Calls++
	hit := f.Calls == f.At
	f.Fired = f.Fired || hit
	f.mu.Unlock()
	if hit && !f.After {
		return lost
	}
	work()
	if hit {
		return lost
	}
	return nil
}

func NewStore() *Store { return &Store{Data: map[string]string{}} }

func (s *Store) Get(_ context.Context, k string) (v string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Gets++
	err = s.Fault.Around(func() { v = s.Data[k] })
	return
}
func (s *Store) Create(_ context.Context, k, value string) (v string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Puts++
	err = s.Fault.Around(func() {
		if s.Data[k] == "" {
			s.Data[k] = value
		}
		v = s.Data[k]
	})
	return
}

// Engine follows the documented rules of the engine for the fields used here.
// TestEngine runs the same cases on the real one.
type Engine struct {
	mu        sync.Mutex
	Accounts  map[tb.Uint128]*tb.Account
	Transfers map[tb.Uint128]tb.Transfer
	Order     []tb.Uint128
	History   map[tb.Uint128][]tb.AccountBalance
	failed    map[tb.Uint128]bool
	resolved  map[tb.Uint128]tb.CreateTransferStatus
	Clock     uint64
	Requests  int
	Fault     *Fault
}

func NewEngine() *Engine {
	return &Engine{History: map[tb.Uint128][]tb.AccountBalance{}, Accounts: map[tb.Uint128]*tb.Account{}, Transfers: map[tb.Uint128]tb.Transfer{}, failed: map[tb.Uint128]bool{},
		resolved: map[tb.Uint128]tb.CreateTransferStatus{}, Clock: uint64(time.Now().UnixNano())}
}
func (d *Engine) enter(work func()) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Requests++
	return d.Fault.Around(work)
}
func (d *Engine) CreateAccounts(rows []tb.Account) (out []tb.CreateAccountResult, err error) {
	err = d.enter(func() {
		for _, a := range rows {
			if old := d.Accounts[a.ID]; old != nil {
				out = append(out, tb.CreateAccountResult{Status: tb.AccountExists, Timestamp: old.Timestamp})
				continue
			}
			d.Clock++
			a.Timestamp = d.Clock
			d.Accounts[a.ID] = &a
			out = append(out, tb.CreateAccountResult{Status: tb.AccountCreated, Timestamp: a.Timestamp})
		}
	})
	return
}
func (d *Engine) LookupAccounts(ids []tb.Uint128) (out []tb.Account, err error) {
	err = d.enter(func() {
		for _, id := range ids {
			if a := d.Accounts[id]; a != nil {
				out = append(out, *a)
			}
		}
	})
	return
}
func (d *Engine) LookupTransfers(ids []tb.Uint128) (out []tb.Transfer, err error) {
	err = d.enter(func() {
		for _, id := range ids {
			if t, ok := d.Transfers[id]; ok {
				out = append(out, t)
			}
		}
	})
	return
}
func (d *Engine) QueryTransfers(q tb.QueryFilter) (out []tb.Transfer, err error) {
	err = d.enter(func() {
		order := slices.Clone(d.Order)
		if q.QueryFilterFlags().Reversed {
			slices.Reverse(order)
		}
		for _, id := range order {
			if t := d.Transfers[id]; t.Ledger == q.Ledger && t.Timestamp >= q.TimestampMin && (q.TimestampMax == 0 || t.Timestamp <= q.TimestampMax) && len(out) < int(q.Limit) {
				out = append(out, t)
			}
		}
	})
	return
}
func (d *Engine) QueryAccounts(q tb.QueryFilter) (out []tb.Account, err error) {
	err = d.enter(func() {
		for _, a := range d.Accounts {
			if a.Ledger == q.Ledger && a.Timestamp >= q.TimestampMin && (q.TimestampMax == 0 || a.Timestamp <= q.TimestampMax) {
				out = append(out, *a)
			}
		}
		slices.SortFunc(out, func(a, b tb.Account) int { return cmp.Compare(a.Timestamp, b.Timestamp) })
		out = out[:min(len(out), int(q.Limit))]
	})
	return
}
func (d *Engine) GetAccountBalances(q tb.AccountFilter) (out []tb.AccountBalance, err error) {
	err = d.enter(func() {
		for _, b := range slices.Backward(d.History[q.AccountID]) {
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

func (d *Engine) One(t tb.Transfer) tb.CreateTransferStatus {
	if old, ok := d.Transfers[t.ID]; ok {
		t.Timestamp = old.Timestamp
		if old != t {
			return tb.TransferExistsWithDifferentFlags
		}
		return tb.TransferExists
	}
	if d.failed[t.ID] {
		return tb.TransferIDAlreadyFailed
	}
	debit, credit := d.Accounts[t.DebitAccountID], d.Accounts[t.CreditAccountID]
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
		hold := d.Transfers[t.PendingID]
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
	d.Clock++
	t.Timestamp = d.Clock
	d.Transfers[t.ID] = t
	d.Order = append(d.Order, t.ID)
	for _, a := range []*tb.Account{debit, credit} {
		d.History[a.ID] = append(d.History[a.ID], tb.AccountBalance{DebitsPending: a.DebitsPending, DebitsPosted: a.DebitsPosted,
			CreditsPending: a.CreditsPending, CreditsPosted: a.CreditsPosted, Timestamp: t.Timestamp})
	}
	return tb.TransferCreated
}

func (d *Engine) CreateTransfers(rows []tb.Transfer) (out []tb.CreateTransferResult, err error) {
	err = d.enter(func() {
		out = make([]tb.CreateTransferResult, len(rows))
		for i := 0; i < len(rows); i++ {
			if !rows[i].TransferFlags().Linked {
				d.answer(&out[i], rows[i], d.One(rows[i]))
				continue
			}
			// Pairs only. The first half is undone if the second fails.
			pair := rows[i : i+2]
			before := map[tb.Uint128]tb.Account{}
			for _, t := range pair {
				for _, id := range []tb.Uint128{t.DebitAccountID, t.CreditAccountID} {
					if a := d.Accounts[id]; a != nil {
						before[id] = *a
					}
				}
			}
			first := d.One(pair[0])
			second := tb.TransferLinkedEventFailed
			if first == tb.TransferCreated {
				if second = d.One(pair[1]); second != tb.TransferCreated {
					first = tb.TransferLinkedEventFailed
					delete(d.Transfers, pair[0].ID)
					d.Order = d.Order[:len(d.Order)-1]
					for id, a := range before {
						*d.Accounts[id] = a
						if h := d.History[id]; len(h) > 0 && h[len(h)-1].Timestamp == d.Clock {
							d.History[id] = h[:len(h)-1]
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
func (d *Engine) answer(out *tb.CreateTransferResult, t tb.Transfer, s tb.CreateTransferStatus) {
	switch s {
	case tb.TransferExceedsCredits, tb.TransferExceedsDebits, tb.TransferDebitAccountNotFound, tb.TransferCreditAccountNotFound:
		d.failed[t.ID] = true
	}
	*out = tb.CreateTransferResult{Status: s, Timestamp: d.Clock}
	if s == tb.TransferCreated || s == tb.TransferExists {
		out.Timestamp = d.Transfers[t.ID].Timestamp
	}
}
