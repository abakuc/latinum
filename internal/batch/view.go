package batch

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// ErrMismatch means that the journal and the engine disagree.
var ErrMismatch = errors.New("mismatch")

// History is the part of the engine that a comparison reads.
type History interface {
	QueryAccounts(tb.QueryFilter) ([]tb.Account, error)
	QueryTransfers(tb.QueryFilter) ([]tb.Transfer, error)
	GetAccountBalances(tb.AccountFilter) ([]tb.AccountBalance, error)
}

// View reads one customer's journal up to a fixed batch. It never waits for
// the writer, and payments may continue meanwhile.
type View struct {
	Tenant string
	Store  Store
	Engine History
}

const page = 8000

// Check refuses a journal in the format before batches.
func (v View) Check(ctx context.Context) error {
	if got, err := v.Store.Get(ctx, oldSlot(v.Tenant)); err != nil || got != "" && got != marker {
		return ErrUnknown
	}
	return nil
}

// Ledger returns the customer's definition of a ledger, and whether there is one.
func (v View) Ledger(ctx context.Context, id uint32) (Instruction, bool, error) {
	text, err := v.Store.Get(ctx, ledgerKey(id))
	if err != nil {
		return Instruction{}, false, ErrUnknown
	}
	rest, mine := strings.CutPrefix(text, strconv.Quote(v.Tenant))
	if !mine {
		return Instruction{}, false, nil
	}
	var e Instruction
	if json.Unmarshal([]byte(rest), &e) != nil || e.text() != rest || e.Kind != "ledger" || e.Ledger != id {
		return Instruction{}, false, ErrUnknown
	}
	return e, true, nil
}

// Ledgers lists the customer's ledgers in the order of registration.
func (v View) Ledgers(ctx context.Context) ([]Instruction, error) {
	var out []Instruction
	for {
		text, err := v.Store.Get(ctx, v.writer().listKey(len(out)))
		if err != nil {
			return nil, ErrUnknown
		}
		if text == "" {
			return out, nil
		}
		id, err := strconv.ParseUint(text, 10, 32)
		if err != nil {
			return nil, ErrUnknown
		}
		e, ok, err := v.Ledger(ctx, uint32(id))
		if err != nil || !ok {
			return nil, ErrUnknown
		}
		out = append(out, e)
	}
}

// Point returns the last batch with a result.
func (v View) Point(ctx context.Context) (uint64, error) {
	w := v.writer()
	n, err := w.end(ctx)
	if err != nil || n == 0 {
		return 0, err
	}
	text, err := v.Store.Get(ctx, w.resultKey(n))
	if err != nil {
		return 0, ErrUnknown
	}
	if text == "" {
		n--
	}
	return n, nil
}

func (v View) writer() *Writer { return &Writer{Tenant: v.Tenant, Store: v.Store} }

type finished struct {
	record
	out outcome
}

// walk reads finished batches from one to another in order, and checks that
// each names the one before. It stops when the function returns false.
func (v View) walk(ctx context.Context, from, to uint64, each func(finished) (bool, error)) error {
	w := v.writer()
	previous := ""
	if from > 1 {
		r, err := w.read(ctx, from-1)
		if err != nil {
			return err
		}
		previous = digest(r.text())
	}
	for from <= to {
		group := make([]finished, min(readsAtOnce, to-from+1))
		done := make(chan error, len(group))
		for i := range group {
			go func() {
				r, err := w.read(ctx, from+uint64(i))
				if err == nil {
					var text string
					text, err = v.Store.Get(ctx, w.resultKey(r.Number))
					o, ok := readOutcome(text, r)
					if err != nil || !ok {
						err = ErrUnknown
					}
					group[i] = finished{r, o}
				}
				done <- err
			}()
		}
		var failed error
		for range group {
			if err := <-done; err != nil {
				failed = err
			}
		}
		if failed != nil {
			return ErrUnknown
		}
		for _, b := range group {
			if b.Previous != previous {
				return ErrUnknown
			}
			previous = b.out.Batch
			if more, err := each(b); err != nil || !more {
				return err
			}
		}
		from += uint64(len(group))
	}
	return nil
}

// Totals are the four sums of an account, as text.
type Totals struct {
	Account        string `json:"account"`
	Normal         string `json:"normal"`
	DebitsPosted   string `json:"debitsPosted"`
	CreditsPosted  string `json:"creditsPosted"`
	DebitsPending  string `json:"debitsPending"`
	CreditsPending string `json:"creditsPending"`
}

type sums struct {
	tb.Account
	entry          Instruction
	dp, cp, dr, cr big.Int
}

func (s *sums) equal(dp, cp, dr, cr tb.Uint128) bool {
	return dp.BigInt().Cmp(&s.dp) == 0 && cp.BigInt().Cmp(&s.cp) == 0 && dr.BigInt().Cmp(&s.dr) == 0 && cr.BigInt().Cmp(&s.cr) == 0
}

// minus evaluates the rule from the sums, without the engine's own flag.
func (s *sums) minus() bool {
	own, spent, held := &s.cp, &s.dp, &s.dr
	if s.entry.Normal == "debit" {
		own, spent, held = &s.dp, &s.cp, &s.cr
	}
	return new(big.Int).Add(spent, held).Cmp(own) > 0
}

// Reconcile rebuilds one ledger from the first batch to the given one, and
// compares every transfer and every account with the engine at that time. It
// keeps only accounts and open holds in memory.
func (v View) Reconcile(ctx context.Context, ledger uint32, to uint64) ([]Totals, error) {
	accounts := []*sums{}
	byID := map[tb.Uint128]*sums{}
	holds := map[tb.Uint128]tb.Transfer{}
	engine := cursor{engine: v.Engine, ledger: ledger}
	last := uint64(0) // the newest time in the journal, on any ledger
	err := v.walk(ctx, 1, to, func(b finished) (bool, error) {
		if newest := b.out.newest(); newest != 0 {
			if oldest(b.out.Results) <= last {
				return false, ErrMismatch
			}
			last = newest
		}
		for i, e := range b.Instructions {
			if e.Ledger != ledger || e.Kind == "ledger" || len(b.out.Results[i].Codes) > 0 {
				continue
			}
			stamps := b.out.Results[i].Stamps
			if e.Kind == "account" {
				a := &sums{Account: e.account(v.Tenant, b.Number), entry: e}
				a.Timestamp = stamps[0]
				if byID[a.ID] != nil {
					return false, ErrMismatch
				}
				accounts, byID[a.ID] = append(accounts, a), a
				continue
			}
			hold, held := holds[transferID(v.Tenant, e.Pending, 0)]
			if e.resolution() && !held {
				return false, ErrMismatch
			}
			for k, want := range e.transfers(v.Tenant, b.Number, hold) {
				want.Timestamp = stamps[k]
				got, err := engine.next()
				if err != nil {
					return false, err
				}
				if got != want {
					return false, ErrMismatch
				}
				debit, credit := byID[want.DebitAccountID], byID[want.CreditAccountID]
				if debit == nil || credit == nil {
					return false, ErrMismatch
				}
				n := want.Amount.BigInt()
				if e.Kind == "reserve" {
					debit.dr.Add(&debit.dr, n)
					credit.cr.Add(&credit.cr, n)
					holds[want.ID] = want
					continue
				}
				if e.resolution() {
					// A reduced capture releases the whole hold.
					whole := hold.Amount.BigInt()
					debit.dr.Sub(&debit.dr, whole)
					credit.cr.Sub(&credit.cr, whole)
					delete(holds, hold.ID)
				}
				if e.Kind != "void" {
					debit.dp.Add(&debit.dp, n)
					credit.cp.Add(&credit.cp, n)
				}
			}
		}
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	if err := v.later(ctx, ledger, to, last, engine.from); err != nil {
		return nil, err
	}
	return v.balances(ledger, last, accounts)
}

// cursor reads a ledger's transfers in the engine's order, a page at a time.
// After the last one it returns an empty transfer.
type cursor struct {
	engine History
	ledger uint32
	from   uint64 // the last one returned
	rows   []tb.Transfer
}

func (c *cursor) next() (tb.Transfer, error) {
	if len(c.rows) == 0 {
		rows, err := c.engine.QueryTransfers(tb.QueryFilter{Ledger: c.ledger, TimestampMin: c.from + 1, Limit: page})
		if err != nil {
			return tb.Transfer{}, ErrUnknown
		}
		if len(rows) == 0 {
			return tb.Transfer{}, nil
		}
		c.rows = rows
	}
	t := c.rows[0]
	if t.Timestamp <= c.from {
		return tb.Transfer{}, ErrUnknown
	}
	c.rows, c.from = c.rows[1:], t.Timestamp
	return t, nil
}

// later checks the transfers that the journal did not name up to the chosen
// batch. Only batches that came later may have put them there, after the last
// time in the journal, and the journal must have those batches.
func (v View) later(ctx context.Context, ledger uint32, to, last, from uint64) error {
	for {
		rows, err := v.Engine.QueryTransfers(tb.QueryFilter{Ledger: ledger, TimestampMin: from + 1, Limit: page})
		if err != nil {
			return ErrUnknown
		}
		newest := uint64(0)
		for _, t := range rows {
			if t.Timestamp <= from {
				return ErrUnknown
			}
			if uint64(t.UserData32) <= to || t.Timestamp <= last {
				return ErrMismatch
			}
			from, newest = t.Timestamp, max(newest, uint64(t.UserData32))
		}
		if newest != 0 {
			for _, n := range []uint64{to + 1, newest} {
				if _, err := v.writer().read(ctx, n); err != nil {
					return ErrUnknown
				}
			}
		}
		if len(rows) < page {
			return nil
		}
	}
}

// balances compares every account with the engine's own totals at that time.
func (v View) balances(ledger uint32, last uint64, accounts []*sums) ([]Totals, error) {
	out := make([]Totals, 0, len(accounts))
	from := uint64(0)
	for at := 0; last > 0; {
		rows, err := v.Engine.QueryAccounts(tb.QueryFilter{Ledger: ledger, TimestampMin: from + 1, TimestampMax: last, Limit: page})
		if err != nil {
			return nil, ErrUnknown
		}
		for _, got := range rows {
			if at == len(accounts) {
				return nil, ErrMismatch
			}
			a := accounts[at]
			at++
			want := a.Account
			want.DebitsPosted, want.CreditsPosted = got.DebitsPosted, got.CreditsPosted
			want.DebitsPending, want.CreditsPending = got.DebitsPending, got.CreditsPending
			if got != want {
				return nil, ErrMismatch
			}
			from = got.Timestamp
			// The account itself may have moved on, so ask for the totals at that time.
			then, err := v.Engine.GetAccountBalances(tb.AccountFilter{
				AccountID: got.ID, TimestampMax: last, Limit: 1,
				Flags: tb.AccountFilterFlags{Debits: true, Credits: true, Reversed: true}.ToUint32(),
			})
			if err != nil || len(then) > 1 {
				return nil, ErrUnknown
			}
			var b tb.AccountBalance
			if len(then) == 1 {
				b = then[0]
			}
			if !a.equal(b.DebitsPosted, b.CreditsPosted, b.DebitsPending, b.CreditsPending) || a.minus() {
				return nil, ErrMismatch
			}
			out = append(out, Totals{a.entry.Account, a.entry.Normal, a.dp.String(), a.cp.String(), a.dr.String(), a.cr.String()})
		}
		if len(rows) < page {
			break
		}
	}
	if len(out) != len(accounts) {
		return nil, ErrMismatch
	}
	return out, nil
}

// Position is a place in the journal: a batch, and an instruction in it.
type Position struct {
	Batch uint64 `json:"batch"`
	Place int    `json:"place"`
}

// Line is one instruction with both of its times. RecordedAt is the engine's.
// The instruction carries SettledAt, if its sender stated one.
type Line struct {
	Instruction
	Position
	RecordedAt string   `json:"recordedAt,omitempty"`
	Codes      []string `json:"codes,omitempty"`
}

// linesAtOnce and batchesAtOnce bound one page of a statement.
const (
	linesAtOnce   = 64
	batchesAtOnce = 256
)

// Statement lists a ledger's instructions with an effect, or its refusals, from
// a position up to a fixed batch. It returns where the next page starts. A page
// can be empty although more follow. The end is reached when the next batch is
// after the last one.
func (v View) Statement(ctx context.Context, ledger uint32, from Position, to uint64, refusals bool) ([]Line, Position, error) {
	from.Batch = max(from.Batch, 1)
	lines := []Line{}
	next := from
	err := v.walk(ctx, from.Batch, min(to, from.Batch+batchesAtOnce-1), func(b finished) (bool, error) {
		for i, e := range b.Instructions {
			if b.Number == from.Batch && i < from.Place || e.Ledger != ledger {
				continue
			}
			got := b.out.Results[i]
			if (len(got.Codes) > 0) != refusals {
				continue
			}
			if repeated(got.Codes) {
				// List a refusal once, where it was first recorded. The same code also
				// stands for a first refusal whose own reason was lost with a host.
				text, err := v.Store.Get(ctx, v.writer().refusalKey(e.Request))
				kept, ok := readRefusal(text)
				if err != nil || !ok {
					return false, ErrUnknown
				}
				if kept.Batch != b.Number {
					continue
				}
			}
			if len(lines) == linesAtOnce {
				next = Position{b.Number, i}
				return false, nil
			}
			line := Line{Instruction: e, Position: Position{b.Number, i}, Codes: got.Codes}
			if len(got.Stamps) > 0 {
				line.RecordedAt = time.Unix(0, int64(got.Stamps[0])).UTC().Format(time.RFC3339Nano)
			}
			lines = append(lines, line)
		}
		next = Position{b.Number + 1, 0}
		return true, nil
	})
	if err != nil {
		return nil, Position{}, err
	}
	return lines, next, nil
}
