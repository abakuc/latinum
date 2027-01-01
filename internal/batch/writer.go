package batch

import (
	"context"
	"math/big"
	"slices"
	"strconv"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// Outcomes of one instruction. Conflict, Denied and Invalid leave no record.
const (
	Done     = "ok"
	Refused  = "refused"
	Conflict = "conflict"
	Denied   = "denied"
	Invalid  = "invalid"
	Unknown  = "unknown"
)

// Answer is final unless its outcome is Unknown.
type Answer struct {
	Outcome string
	Codes   []string
}

const (
	// Reads during the start only. A payment makes no such reads.
	readsAtOnce = 16
	// remembered bounds the account names held in memory.
	remembered = 100_000
)

// Writer carries out batches for one customer, one at a time. It is not safe
// for concurrent use: see Queue.
type Writer struct {
	Tenant string
	Store  Store
	Engine Engine
	// Hourly keeps running totals of the last hour, for guards with a limit.
	Hourly bool
	Now    func() time.Time

	ready    bool
	number   uint64 // the last batch
	previous string // its digest
	stamp    uint64 // the newest engine time in the journal
	ledgers  []uint32
	accounts map[string]bool
	spent    []spending // oldest first
	totals   map[uint32]*big.Int
}

// Guard decides whether one request may go ahead. The writer asks it when the
// instruction's turn comes, so that a decision is never older than the last
// payment.
type Guard interface {
	// Allow is asked first, and also for a repeat.
	Allow(context.Context, Instruction) bool
	// Limit is the most that may be spent on one ledger in an hour, or nil.
	Limit() *big.Int
	// Reviews reports whether a second person must have approved a payment.
	Reviews() bool
	// Reviewed uses up that approval. A repeat may use the same one again.
	Reviewed(ctx context.Context, e Instruction, repeat bool) bool
}

type spending struct {
	stamp  uint64
	ledger uint32
	sum    *big.Int
}

func (w *Writer) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Writer) batchKey(n uint64) string  { return key("batch", w.Tenant, n) }
func (w *Writer) resultKey(n uint64) string { return key("result", w.Tenant, n) }
func ledgerKey(id uint32) string            { return key("ledger", id) }
func (w *Writer) listKey(n int) string      { return key("ledgers", w.Tenant, n) }
func (w *Writer) refusalKey(request string) string {
	return key("refusal", w.Tenant, request)
}
func (w *Writer) registeredKey(request string) string {
	return key("registered", w.Tenant, request)
}
func (w *Writer) accountKey(ledger uint32, name string) string {
	return key("account", w.Tenant, ledger, name)
}

// put stores a record that no other writer may have stored differently.
func (w *Writer) put(ctx context.Context, k, value string) error {
	if got, err := w.Store.Create(ctx, k, value); err != nil || got != value {
		return ErrUnknown
	}
	return nil
}

// Open finds the end of the journal and finishes its last batch. Until it
// succeeds the writer posts nothing.
func (w *Writer) Open(ctx context.Context) error {
	w.ready = false
	w.accounts = map[string]bool{}
	w.ledgers, w.spent, w.totals = nil, nil, map[uint32]*big.Int{}
	// The first slot of the old format holds a marker. An older host cannot read
	// it and stops, and an old journal is refused here.
	if err := w.put(ctx, oldSlot(w.Tenant), marker); err != nil {
		return err
	}
	if err := w.room(); err != nil {
		return err
	}
	for {
		v, err := w.Store.Get(ctx, w.listKey(len(w.ledgers)))
		if err != nil {
			return ErrUnknown
		}
		if v == "" {
			break
		}
		id, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return ErrUnknown
		}
		w.ledgers = append(w.ledgers, uint32(id))
	}
	n, err := w.end(ctx)
	if err != nil {
		return err
	}
	w.number, w.previous, w.stamp = 0, "", 0
	if n > 0 {
		r, err := w.read(ctx, n)
		if err != nil {
			return err
		}
		if n > 1 {
			before, err := w.read(ctx, n-1)
			if err != nil || digest(before.text()) != r.Previous {
				return ErrUnknown
			}
		} else if r.Previous != "" {
			return ErrUnknown
		}
		if err := w.witness(n); err != nil {
			return err
		}
		if err := w.recall(ctx, n); err != nil {
			return err
		}
		w.number, w.previous = n, digest(r.text())
		text, err := w.Store.Get(ctx, w.resultKey(n))
		if err != nil {
			return ErrUnknown
		}
		if text == "" {
			if _, err := w.carry(ctx, r); err != nil {
				return err
			}
		} else if o, ok := readOutcome(text, r); !ok {
			return ErrUnknown
		} else {
			w.count(r, o)
		}
	} else if err := w.witness(0); err != nil {
		return err
	}
	w.ready = true
	return nil
}

// room refuses an engine that cannot take the largest batch in one request, as
// in its development mode. A stored batch that can never be sent would stop the
// customer for good. The client applies one limit to lookups and transfers.
func (w *Writer) room() error {
	ids := make([]tb.Uint128, 3*MaxInstructions)
	for i := range ids {
		ids[i] = tb.ToUint128(1)
	}
	if _, err := w.Engine.LookupTransfers(ids); err != nil {
		return ErrEngine
	}
	return nil
}

// end finds the last batch by doubling and halving. Batches have no gaps, and
// witness checks the answer against the engine.
func (w *Writer) end(ctx context.Context) (uint64, error) {
	has := func(n uint64) (bool, error) {
		v, err := w.Store.Get(ctx, w.batchKey(n))
		if err != nil {
			return false, ErrUnknown
		}
		return v != "", nil
	}
	return search(has)
}

// search finds the last of a row of numbers without gaps that starts at 1.
func search(has func(uint64) (bool, error)) (uint64, error) {
	low, high := uint64(0), uint64(1)
	for {
		ok, err := has(high)
		if err != nil {
			return 0, err
		}
		if !ok {
			break
		}
		if high > MaxBatches {
			return 0, ErrUnknown
		}
		low, high = high, 2*high
	}
	for high-low > 1 {
		mid := low + (high-low)/2
		ok, err := has(mid)
		if err != nil {
			return 0, err
		}
		if ok {
			low = mid
		} else {
			high = mid
		}
	}
	return low, nil
}

// witness asks the engine for its newest transfer on each ledger. One from a
// later batch means that the journal lost a record.
func (w *Writer) witness(n uint64) error {
	for _, id := range w.ledgers {
		rows, err := w.Engine.QueryTransfers(tb.QueryFilter{Ledger: id, Limit: 1, Flags: tb.QueryFilterFlags{Reversed: true}.ToUint32()})
		if err != nil || len(rows) > 1 || len(rows) == 1 && uint64(rows[0].UserData32) > n {
			return ErrUnknown
		}
	}
	return nil
}

func (w *Writer) read(ctx context.Context, n uint64) (record, error) {
	text, err := w.Store.Get(ctx, w.batchKey(n))
	if err != nil {
		return record{}, ErrUnknown
	}
	r, ok := readRecord(text, w.Tenant, n)
	if !ok {
		return record{}, ErrUnknown
	}
	return r, nil
}

func (w *Writer) hourAgo() uint64 { return uint64(w.now().Add(-time.Hour).UnixNano()) }

// recall rebuilds the spending of the last hour from the batches before n, and
// the newest time. It stops at the first batch that is older.
func (w *Writer) recall(ctx context.Context, n uint64) error {
	type pair struct {
		r record
		o outcome
	}
	since := w.hourAgo()
	var found []pair
	for n > 1 {
		size := min(readsAtOnce, n-1)
		if len(found) == 0 {
			size = 1
		}
		group := make([]pair, size)
		done := make(chan error, size)
		for i := range group {
			go func(at uint64) {
				r, err := w.read(ctx, at)
				if err == nil {
					var text string
					text, err = w.Store.Get(ctx, w.resultKey(at))
					var ok bool
					if group[i].o, ok = readOutcome(text, r); err != nil || !ok {
						err = ErrUnknown
					}
				}
				group[i].r = r
				done <- err
			}(n - 1 - uint64(i))
		}
		failed := false
		for range group {
			failed = <-done != nil || failed
		}
		if failed {
			return ErrUnknown
		}
		found = append(found, group...)
		n -= size
		newest := uint64(0)
		for _, p := range group {
			newest = max(newest, p.o.newest())
		}
		// Without a limit only the newest time is needed.
		if newest != 0 && (!w.Hourly || newest < since) {
			break
		}
	}
	for _, p := range slices.Backward(found) {
		w.count(p.r, p.o)
	}
	return nil
}

func (o outcome) newest() uint64 {
	last := uint64(0)
	for _, r := range o.Results {
		for _, s := range r.Stamps {
			last = max(last, s)
		}
	}
	return last
}

// count adds a finished batch to the running totals. All of it counts until
// its newest payment is an hour old.
func (w *Writer) count(r record, o outcome) {
	newest := o.newest()
	w.stamp = max(w.stamp, newest)
	if !w.Hourly {
		return
	}
	w.expire()
	sums := map[uint32]*big.Int{}
	for i, e := range r.Instructions {
		if v := e.exposure(); len(o.Results[i].Codes) == 0 && v.Sign() > 0 {
			if sums[e.Ledger] == nil {
				sums[e.Ledger] = new(big.Int)
			}
			sums[e.Ledger].Add(sums[e.Ledger], v)
		}
	}
	for id, sum := range sums {
		w.spent = append(w.spent, spending{newest, id, sum})
		if w.totals[id] == nil {
			w.totals[id] = new(big.Int)
		}
		w.totals[id].Add(w.totals[id], sum)
	}
}

// Submit carries out one batch and answers every instruction in order. With an
// error nothing about the batch is known, and Open must run again. There is
// either no guard or one for each instruction.
func (w *Writer) Submit(ctx context.Context, batch []Instruction, guards ...Guard) ([]Answer, error) {
	if !w.ready {
		return nil, ErrUnknown
	}
	answers, err := w.submit(ctx, batch, guards)
	if err != nil {
		w.ready = false
		return nil, err
	}
	return answers, nil
}

func (w *Writer) submit(ctx context.Context, batch []Instruction, guards []Guard) ([]Answer, error) {
	answers := make([]Answer, len(batch))
	if !fits(batch) {
		for i := range answers {
			answers[i].Outcome = Invalid
		}
		return answers, nil
	}
	if len(guards) != 0 && len(guards) != len(batch) {
		return nil, ErrUnknown
	}
	if batch[0].registration() {
		if len(guards) > 0 && guards[0] != nil && !guards[0].Allow(ctx, batch[0]) {
			return []Answer{{Outcome: Denied}}, nil
		}
		return w.register(ctx, batch[0])
	}
	if err := w.screen(ctx, batch, answers); err != nil {
		return nil, err
	}
	for i, e := range batch {
		if answers[i].Outcome == "" && e.ahead(w.now()) {
			answers[i].Outcome = Invalid
		}
	}
	if len(guards) > 0 {
		if err := w.admit(ctx, batch, guards, answers); err != nil {
			return nil, err
		}
	}
	r := record{Tenant: w.Tenant, Number: w.number + 1, Previous: w.previous}
	var at []int
	for i, e := range batch {
		if answers[i].Outcome == "" {
			r.Instructions = append(r.Instructions, e)
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return answers, nil
	}
	o, err := w.claim(ctx, r)
	if err != nil {
		return nil, err
	}
	for k, i := range at {
		if answers[i], err = w.answer(ctx, batch[i], o.Results[k]); err != nil {
			return nil, err
		}
	}
	return answers, nil
}

// fits reports whether the instructions may share one batch: all well formed,
// no request twice, and none that resolves a hold made in the same batch.
func fits(batch []Instruction) bool {
	if len(batch) == 0 || len(batch) > MaxInstructions {
		return false
	}
	seen := map[string]bool{}
	size := 512
	for _, e := range batch {
		if !e.wellFormed() || e.registration() && len(batch) > 1 || seen[e.Request] {
			return false
		}
		seen[e.Request] = true
		size += len(e.text()) + 1
	}
	for _, e := range batch {
		if e.Pending != "" && seen[e.Pending] {
			return false
		}
	}
	return size <= MaxBytes
}

// screen settles every instruction that needs no new record: repeats, unknown
// accounts, and holds that do not exist. It asks the engine once.
func (w *Writer) screen(ctx context.Context, batch []Instruction, answers []Answer) error {
	ids := make([]tb.Uint128, 0, 2*len(batch))
	for _, e := range batch {
		ids = append(ids, transferID(w.Tenant, e.Request, 0), transferID(w.Tenant, e.Request, 1))
		if e.Pending != "" {
			ids = append(ids, transferID(w.Tenant, e.Pending, 0))
		}
	}
	found, err := w.transfers(ids)
	if err != nil {
		return err
	}
	for i, e := range batch {
		first, posted := found[transferID(w.Tenant, e.Request, 0)]
		_, second := found[transferID(w.Tenant, e.Request, 1)]
		if posted || second {
			if !posted || first.UserData128 != e.mark() {
				answers[i].Outcome = Conflict
			} else if second != (e.Kind == "linked") || uint64(first.UserData32) > w.number {
				return ErrUnknown
			} else {
				answers[i].Outcome = Done
			}
			continue
		}
		for _, name := range e.accounts() {
			ok, err := w.known(ctx, e.Ledger, name)
			if err != nil {
				return err
			}
			if !ok {
				answers[i].Outcome = Conflict
			}
		}
		if e.resolution() {
			hold, ok := found[transferID(w.Tenant, e.Pending, 0)]
			if !ok || !hold.TransferFlags().Pending || hold.Ledger != e.Ledger ||
				e.Kind == "partial" && number(e.Amount).Cmp(hold.Amount.BigInt()) >= 0 {
				answers[i].Outcome = Conflict
			}
		}
	}
	return nil
}

// transfers reads transfers by ID, in as many requests as the engine needs.
func (w *Writer) transfers(ids []tb.Uint128) (map[tb.Uint128]tb.Transfer, error) {
	out := make(map[tb.Uint128]tb.Transfer, len(ids))
	for part := range slices.Chunk(ids, 8000) {
		rows, err := w.Engine.LookupTransfers(part)
		if err != nil || len(rows) > len(part) {
			return nil, ErrUnknown
		}
		for _, t := range rows {
			out[t.ID] = t
		}
	}
	return out, nil
}

// known reports whether the customer registered the account.
func (w *Writer) known(ctx context.Context, ledger uint32, name string) (bool, error) {
	k := w.accountKey(ledger, name)
	if w.accounts[k] {
		return true, nil
	}
	v, err := w.Store.Get(ctx, k)
	if err != nil {
		return false, ErrUnknown
	}
	if v == "" {
		return false, nil
	}
	if len(w.accounts) >= remembered {
		clear(w.accounts)
	}
	w.accounts[k] = true
	return true, nil
}

// expire takes what is more than an hour old out of the running totals.
func (w *Writer) expire() {
	since := w.hourAgo()
	for len(w.spent) > 0 && w.spent[0].stamp < since {
		s := w.spent[0]
		w.totals[s.ledger].Sub(w.totals[s.ledger], s.sum)
		w.spent = w.spent[1:]
	}
}

// admit asks each guard, in order. A repeat needs permission too, but spends
// nothing new.
func (w *Writer) admit(ctx context.Context, batch []Instruction, guards []Guard, answers []Answer) error {
	w.expire()
	totals := map[uint32]*big.Int{}
	for i, e := range batch {
		g := guards[i]
		seen := answers[i].Outcome == Done
		if g == nil || answers[i].Outcome != "" && !seen {
			continue
		}
		if !g.Allow(ctx, e) {
			answers[i].Outcome = Denied
			continue
		}
		sum := e.exposure()
		if sum.Sign() == 0 {
			continue
		}
		if totals[e.Ledger] == nil {
			totals[e.Ledger] = new(big.Int)
			if t := w.totals[e.Ledger]; t != nil {
				totals[e.Ledger].Set(t)
			}
		}
		sum.Add(sum, totals[e.Ledger])
		// The lookup does not show a repeat of a refusal. Its record does, and is
		// read only where the answer depends on it.
		over := !seen && g.Limit() != nil && sum.Cmp(g.Limit()) > 0
		if !seen && (over || g.Reviews()) {
			text, err := w.Store.Get(ctx, w.refusalKey(e.Request))
			if err != nil {
				return ErrUnknown
			}
			if text != "" {
				kept, ok := readRefusal(text)
				if !ok {
					return ErrUnknown
				}
				if kept.Instruction != e {
					answers[i].Outcome = Conflict
					continue
				}
				seen = true
			}
		}
		if over && !seen || g.Reviews() && !g.Reviewed(ctx, e, seen) {
			answers[i].Outcome = Denied
			continue
		}
		if !seen {
			totals[e.Ledger] = sum
		}
	}
	return nil
}

// claim stores the next batch and carries it out. From here on, anything but
// a stored result needs Open.
func (w *Writer) claim(ctx context.Context, r record) (outcome, error) {
	if r.Number > MaxBatches {
		return outcome{}, ErrUnknown
	}
	w.ready = false
	text := r.text()
	if err := w.put(ctx, w.batchKey(r.Number), text); err != nil {
		return outcome{}, err
	}
	w.number, w.previous = r.Number, digest(text)
	o, err := w.carry(ctx, r)
	if err != nil {
		return outcome{}, err
	}
	w.ready = true
	return o, nil
}

// carry sends a stored batch and stores its result. Sending it again has no
// second effect.
func (w *Writer) carry(ctx context.Context, r record) (outcome, error) {
	var results []Result
	var err error
	if r.Instructions[0].registration() {
		results, err = w.enrol(ctx, r.Instructions[0])
	} else {
		results, err = w.post(r)
	}
	if err != nil {
		return outcome{}, ErrUnknown
	}
	o := outcome{Batch: digest(r.text()), Results: results}
	var refused []refusal
	for i, v := range results {
		if len(v.Codes) == 0 || r.Instructions[i].registration() {
			continue
		}
		// A repeat of a refusal keeps the first record. So does a batch sent again,
		// whose first reason is the true one.
		mine := refusal{r.Number, r.Instructions[i], v.Codes}
		text, err := w.Store.Create(ctx, w.refusalKey(mine.Instruction.Request), mine.text())
		if err != nil {
			return outcome{}, ErrUnknown
		}
		kept, ok := readRefusal(text)
		if !ok || kept.Batch > r.Number || kept.Batch < r.Number && !repeated(v.Codes) {
			return outcome{}, ErrUnknown
		}
		if kept.Batch == r.Number {
			if kept.Instruction != mine.Instruction {
				return outcome{}, ErrUnknown
			}
			results[i].Codes = kept.Codes
			refused = append(refused, kept)
		}
	}
	if err := w.spend(refused); err != nil {
		return outcome{}, err
	}
	text := o.text()
	if _, ok := readOutcome(text, r); !ok || o.newest() != 0 && oldest(results) <= w.stamp {
		return outcome{}, ErrUnknown
	}
	if err := w.put(ctx, w.resultKey(r.Number), text); err != nil {
		return outcome{}, err
	}
	w.count(r, o)
	return o, nil
}

func oldest(results []Result) uint64 {
	for _, r := range results {
		if len(r.Stamps) > 0 {
			return r.Stamps[0]
		}
	}
	return 0
}

// answer turns a stored result into the client's answer. A repeat of an
// earlier refusal gets the original answer, or a conflict for other terms.
func (w *Writer) answer(ctx context.Context, e Instruction, r Result) (Answer, error) {
	if len(r.Codes) == 0 {
		return Answer{Outcome: Done}, nil
	}
	if repeated(r.Codes) {
		text, err := w.Store.Get(ctx, w.refusalKey(e.Request))
		if err != nil {
			return Answer{}, ErrUnknown
		}
		kept, ok := readRefusal(text)
		if !ok {
			return Answer{}, ErrUnknown
		}
		if kept.Instruction != e {
			return Answer{Outcome: Conflict}, nil
		}
		return Answer{Refused, kept.Codes}, nil
	}
	return Answer{Refused, r.Codes}, nil
}
