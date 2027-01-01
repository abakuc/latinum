package batch

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const (
	// A segment closes at the first batch that reaches either number.
	SegmentInstructions = 100_000
	SegmentBatches      = 10_000
	// pageRows keeps a page within MaxBytes, whatever its names and totals are.
	pageRows = 500
	// behind is how many segments may wait to be checked before payments wait.
	behind = 3
	// SealLedger holds the seals of all customers in the engine. It is below the
	// numbers that a customer can name.
	SealLedger = 1
	// SealCode marks the transfers that carry a seal, and their accounts.
	SealCode = 3
)

// Books is an engine that can be written and compared.
type Books interface {
	Engine
	History
}

// seal closes a checked segment. Its digest is kept in the engine, so a later
// change to it, or to anything it names, can be found.
type seal struct {
	Tenant       string `json:"tenant"`
	Number       uint64 `json:"seal"`
	Previous     string `json:"previous"` // the digest of the seal before
	First        uint64 `json:"first"`
	Last         uint64 `json:"last"`
	Batch        string `json:"batch"`   // the digest of the last batch
	Results      string `json:"results"` // a digest over every result in it
	Time         uint64 `json:"time"`    // the engine's newest time up to there
	Instructions uint64 `json:"instructions"`
	Refusals     uint64 `json:"refusals"`
	Transfers    uint64 `json:"transfers"`
	Ledgers      tree   `json:"ledgers"`
	Accounts     tree   `json:"accounts"`
	Holds        tree   `json:"holds"`
}

func (s seal) text() string { b, _ := json.Marshal(s); return string(b) }

// tree is a list in pages. Each page is stored under its digest. If there are
// several, pages of digests lead to them, up to one root.
type tree struct {
	Count int    `json:"count"`
	Root  string `json:"root,omitempty"`
}

// ledger, account and open hold, as a seal lists them. The rest of each engine
// record follows from these.
type (
	ledgerRow  uint32
	accountRow struct {
		Ledger  uint32 `json:"l"`
		Name    string `json:"n"`
		Normal  string `json:"s"`
		Request string `json:"r"`
		Batch   uint64 `json:"b"`
		Time    uint64 `json:"t"`
		Totals  string `json:"v"` // posted and pending, debits before credits
	}
	holdRow struct {
		Ledger  uint32 `json:"l"`
		Request string `json:"r"`
		Debit   string `json:"d"`
		Credit  string `json:"c"`
		Amount  string `json:"a"`
		Batch   uint64 `json:"b"`
		Time    uint64 `json:"t"`
	}
)

// Sealer checks and seals one customer's segments, in order. It is not safe for
// concurrent use, except for the methods that the queue calls.
type Sealer struct {
	Tenant string
	Store  Store
	Engine Books
	// Tests use smaller segments.
	Instructions, Batches uint64
	// Pause is the shortest time between two rounds in the background.
	Pause time.Duration
	// Stopped is told once that the customer was stopped.
	Stopped func(error)

	open     bool
	sealed   uint64 // the last seal
	previous string // its digest
	checked  uint64 // the last batch that was compared
	batch    string // its digest
	results  string // the digest over the results of the open segment
	first    uint64 // its first batch
	counted  uint64 // instructions in it
	known    int    // accounts in the last seal
	pages    map[string]bool
	books    *books

	mu      sync.Mutex
	change  chan struct{}
	stopped error
	written uint64 // the last finished batch
	done    uint64 // the last compared one
	waiting []written
	sum     uint64 // instructions in waiting
}

type written struct{ number, count uint64 }

func (s *Sealer) view() View { return View{s.Tenant, s.Store, s.Engine} }

func (s *Sealer) sealKey(n uint64) string { return key("seal", s.Tenant, n) }

func (s *Sealer) pageKey(digest string) string { return key("page", s.Tenant, digest) }

func (s *Sealer) limits() (instructions, batches uint64) {
	instructions, batches = s.Instructions, s.Batches
	if instructions == 0 {
		instructions = SegmentInstructions
	}
	if batches == 0 {
		batches = SegmentBatches
	}
	return
}

// sealTransfers are the two linked transfers that carry a seal's digest. Their
// IDs depend only on the customer and the number.
func sealTransfers(tenant string, n uint64, digest string) [2]tb.Transfer {
	raw, _ := hex.DecodeString(digest)
	t := tb.Transfer{
		ID: engineID("seal", tenant, n, 0), Ledger: SealLedger, Code: SealCode, Amount: tb.ToUint128(1), UserData64: n,
		DebitAccountID: engineID("seals", tenant, 0), CreditAccountID: engineID("seals", tenant, 1),
		UserData128: tb.BytesToUint128([16]byte(raw[:16])), Flags: tb.TransferFlags{Linked: true}.ToUint16(),
	}
	second := t
	second.ID, second.Flags = engineID("seal", tenant, n, 1), 0
	second.UserData128 = tb.BytesToUint128([16]byte(raw[16:]))
	return [2]tb.Transfer{t, second}
}

// witnessed returns what the engine holds for a seal number: nothing, or both
// halves.
func (s *Sealer) witnessed(n uint64) ([]tb.Transfer, error) {
	rows, err := s.Engine.LookupTransfers([]tb.Uint128{engineID("seal", s.Tenant, n, 0), engineID("seal", s.Tenant, n, 1)})
	if err != nil {
		return nil, ErrUnknown
	}
	if len(rows) == 1 {
		return nil, ErrMismatch
	}
	return rows, nil
}

// carries compares both halves with a digest.
func carries(rows []tb.Transfer, tenant string, n uint64, digest string) bool {
	if len(rows) != 2 {
		return false
	}
	want := sealTransfers(tenant, n, digest)
	for i := range want {
		want[i].Timestamp = rows[i].Timestamp
	}
	return want == [2]tb.Transfer(rows)
}

// witness puts a seal's digest into the engine and reads it back.
func (s *Sealer) witness(n uint64, digest string) error {
	rows := sealTransfers(s.Tenant, n, digest)
	accounts := []tb.Account{{ID: rows[0].DebitAccountID, Ledger: SealLedger, Code: SealCode}, {ID: rows[0].CreditAccountID, Ledger: SealLedger, Code: SealCode}}
	if _, err := s.Engine.CreateAccounts(accounts); err != nil {
		return ErrUnknown
	}
	if _, err := s.Engine.CreateTransfers(rows[:]); err != nil {
		return ErrUnknown
	}
	got, err := s.witnessed(n)
	if err != nil {
		return err
	}
	if len(got) == 0 {
		return ErrUnknown
	}
	if !carries(got, s.Tenant, n, digest) {
		return ErrMismatch
	}
	return nil
}

// Open continues after the last seal that the engine knows. A seal that is only
// in the store was interrupted, so its segment is checked again.
func (s *Sealer) Open(ctx context.Context) error {
	n, err := search(s.has)
	if err != nil {
		s.open = false
		return err
	}
	return s.openAt(ctx, n)
}

// has tells whether the engine knows a seal.
func (s *Sealer) has(n uint64) (bool, error) {
	rows, err := s.witnessed(n)
	return len(rows) > 0, err
}

// openAt continues after the given seal, or from the first batch after 0.
func (s *Sealer) openAt(ctx context.Context, n uint64) error {
	s.open = false
	s.sealed, s.previous, s.checked, s.batch, s.results, s.first, s.counted, s.known = 0, "", 0, "", "", 1, 0, 0
	s.pages, s.books = map[string]bool{}, newBooks(s.Tenant, s.Engine, 0)
	if n > 0 {
		if err := s.load(ctx, n); err != nil {
			return err
		}
	}
	s.open = true
	return nil
}

// load rebuilds the totals and the open holds from a seal, and checks the seal
// and every page against the digest in the engine.
func (s *Sealer) load(ctx context.Context, n uint64) error {
	rows, err := s.witnessed(n)
	if err != nil {
		return err
	}
	text, err := s.Store.Get(ctx, s.sealKey(n))
	if err != nil {
		return ErrUnknown
	}
	var c seal
	if !carries(rows, s.Tenant, n, digest(text)) || json.Unmarshal([]byte(text), &c) != nil || c.Tenant != s.Tenant || c.Number != n {
		return ErrMismatch
	}
	k := s.books
	k.start, k.last = c.Time, c.Time
	if err := each(ctx, s, c.Ledgers, func(r ledgerRow) bool {
		k.ledgers = append(k.ledgers, uint32(r))
		return true
	}); err != nil {
		return err
	}
	if err := each(ctx, s, c.Accounts, func(r accountRow) bool {
		e := Instruction{Kind: "account", Request: r.Request, Ledger: r.Ledger, Account: r.Name, Normal: r.Normal}
		a := &sums{Account: e.account(s.Tenant, r.Batch), entry: e}
		a.Timestamp = r.Time
		v := strings.Split(r.Totals, " ")
		if len(v) != 4 {
			return false
		}
		for i, sum := range []*big.Int{&a.dp, &a.cp, &a.dr, &a.cr} {
			if _, ok := sum.SetString(v[i], 10); !ok {
				return false
			}
		}
		return k.open(a)
	}); err != nil {
		return err
	}
	if err := each(ctx, s, c.Holds, func(r holdRow) bool {
		e := Instruction{Kind: "reserve", Request: r.Request, Ledger: r.Ledger, Debit: r.Debit, Credit: r.Credit, Amount: r.Amount}
		t := e.transfers(s.Tenant, r.Batch, tb.Transfer{})[0]
		t.Timestamp = r.Time
		k.holds[t.ID] = hold{t, e}
		return true
	}); err != nil {
		return err
	}
	s.sealed, s.previous, s.checked, s.batch, s.first, s.known = n, digest(text), c.Last, c.Batch, c.Last+1, len(k.accounts)
	return nil
}

// each reads the rows of a tree in order.
func each[T any](ctx context.Context, s *Sealer, t tree, use func(T) bool) error {
	if t.Count <= 0 {
		if t != (tree{}) {
			return ErrMismatch
		}
		return nil
	}
	pages := []string{t.Root}
	levels := 0
	for n := (t.Count + pageRows - 1) / pageRows; n > 1; n = (n + pageRows - 1) / pageRows {
		levels++
	}
	for ; levels >= 0; levels-- {
		var next []string
		for _, d := range pages {
			text, err := s.Store.Get(ctx, s.pageKey(d))
			if err != nil {
				return ErrUnknown
			}
			if digest(text) != d {
				return ErrMismatch
			}
			s.pages[d] = true
			if levels > 0 {
				var names []string
				if json.Unmarshal([]byte(text), &names) != nil {
					return ErrMismatch
				}
				next = append(next, names...)
				continue
			}
			var rows []T
			if json.Unmarshal([]byte(text), &rows) != nil {
				return ErrMismatch
			}
			t.Count -= len(rows)
			for _, r := range rows {
				if !use(r) {
					return ErrMismatch
				}
			}
		}
		pages = next
	}
	if t.Count != 0 {
		return ErrMismatch
	}
	return nil
}

// plant stores rows as a tree. A page of the last seal that is still the same
// is not written again.
func plant[T any](ctx context.Context, s *Sealer, used map[string]bool, rows []T) (tree, error) {
	names, err := pagesOf(ctx, s, used, rows)
	for err == nil && len(names) > 1 {
		names, err = pagesOf(ctx, s, used, names)
	}
	if err != nil || len(names) == 0 {
		return tree{}, err
	}
	return tree{len(rows), names[0]}, nil
}

func pagesOf[T any](ctx context.Context, s *Sealer, used map[string]bool, rows []T) ([]string, error) {
	var names []string
	for part := range slices.Chunk(rows, pageRows) {
		raw, _ := json.Marshal(part)
		d := digest(string(raw))
		if !s.pages[d] && !used[d] {
			got, err := s.Store.Create(ctx, s.pageKey(d), string(raw))
			if err != nil {
				return nil, ErrUnknown
			}
			if got != string(raw) {
				return nil, ErrMismatch
			}
		}
		used[d] = true
		names = append(names, d)
	}
	return names, nil
}

// Advance compares finished batches up to the given one and seals every segment
// that closes on the way. After an error Open runs again. ErrMismatch is final:
// nothing is sealed after it and nothing is repaired.
func (s *Sealer) Advance(ctx context.Context, to uint64) error {
	err := s.advance(ctx, to)
	if err != nil {
		s.open = false
	}
	if err == errDamaged {
		return ErrMismatch
	}
	return err
}

func (s *Sealer) advance(ctx context.Context, to uint64) error {
	if !s.open {
		if err := s.Open(ctx); err != nil {
			return err
		}
		// What is sealed already needs no waiting for.
		s.compared(s.checked)
	}
	instructions, batches := s.limits()
	return s.view().follow(ctx, s.checked+1, to, func(b finished) (bool, error) {
		if err := s.take(ctx, b); err != nil {
			return false, err
		}
		if s.halted() { // A full check may have found a difference meanwhile.
			return false, ErrMismatch
		}
		if s.counted >= instructions || b.Number-s.first+1 >= batches {
			if err := s.close(ctx); err != nil {
				return false, err
			}
		}
		s.compared(b.Number)
		return true, nil
	})
}

// compare takes finished batches up to the given one and seals nothing.
func (s *Sealer) compare(ctx context.Context, to uint64) error {
	return s.view().follow(ctx, s.checked+1, to, func(b finished) (bool, error) { return true, s.take(ctx, b) })
}

// take compares one batch and adds it to the open segment.
func (s *Sealer) take(ctx context.Context, b finished) error {
	if b.Previous != s.batch {
		return ErrMismatch
	}
	if err := s.books.add(b); err != nil {
		return err
	}
	if err := s.refused(ctx, b); err != nil {
		return err
	}
	s.results = digest(s.results + b.out.text())
	s.checked, s.batch = b.Number, b.out.Batch
	s.counted += uint64(len(b.Instructions))
	return nil
}

// refused compares each refusal with the record under its request ID. The engine
// keeps nothing about a refusal, so these two are all there is.
func (s *Sealer) refused(ctx context.Context, b finished) error {
	for i, e := range b.Instructions {
		codes := b.out.Results[i].Codes
		if len(codes) == 0 || e.registration() {
			continue
		}
		text, err := s.Store.Get(ctx, s.view().writer().refusalKey(e.Request))
		if err != nil {
			return ErrUnknown
		}
		kept, ok := readRefusal(text)
		// A later batch may send a refused ID again, also with other terms.
		first := kept.Batch == b.Number && kept.Instruction == e && slices.Equal(kept.Codes, codes)
		again := kept.Batch < b.Number && kept.Instruction.Request == e.Request && repeated(codes)
		if !ok || !first && !again {
			return ErrMismatch
		}
	}
	return nil
}

// close finishes the comparison of the open segment and seals it.
func (s *Sealer) close(ctx context.Context) error {
	k := s.books
	if err := s.settle(); err != nil {
		return err
	}
	c := seal{
		Tenant: s.Tenant, Number: s.sealed + 1, Previous: s.previous, First: s.first, Last: s.checked, Batch: s.batch, Results: s.results, Time: k.last,
		Instructions: k.instructions, Refusals: k.refusals, Transfers: k.transfers,
	}
	used := map[string]bool{}
	ledgers := make([]ledgerRow, len(k.ledgers))
	for i, id := range k.ledgers {
		ledgers[i] = ledgerRow(id)
	}
	accounts := make([]accountRow, len(k.accounts))
	for i, a := range k.accounts {
		accounts[i] = accountRow{a.entry.Ledger, a.entry.Account, a.entry.Normal, a.entry.Request, uint64(a.UserData32), a.Timestamp,
			strings.Join([]string{a.dp.String(), a.cp.String(), a.dr.String(), a.cr.String()}, " ")}
	}
	holds := make([]holdRow, 0, len(k.holds))
	for _, h := range k.holds {
		holds = append(holds, holdRow{h.entry.Ledger, h.entry.Request, h.entry.Debit, h.entry.Credit, h.entry.Amount, uint64(h.UserData32), h.Timestamp})
	}
	slices.SortFunc(holds, func(a, b holdRow) int { return int(int64(a.Time - b.Time)) })
	var err error
	if c.Ledgers, err = plant(ctx, s, used, ledgers); err != nil {
		return err
	}
	if c.Accounts, err = plant(ctx, s, used, accounts); err != nil {
		return err
	}
	if c.Holds, err = plant(ctx, s, used, holds); err != nil {
		return err
	}
	// The document comes first. The engine then shows that it was finished.
	text := c.text()
	kept, err := s.Store.Create(ctx, s.sealKey(c.Number), text)
	if err != nil {
		return ErrUnknown
	}
	if kept != text {
		return ErrMismatch
	}
	if err := s.witness(c.Number, digest(text)); err != nil {
		return err
	}
	s.results = ""
	s.sealed, s.previous, s.first, s.counted, s.known, s.pages = c.Number, digest(text), c.Last+1, 0, len(k.accounts), used
	k.instructions, k.refusals, k.transfers = 0, 0, 0
	clear(k.moved)
	return nil
}

// settle compares what single batches cannot show: that the engine has nothing
// more in this period, and the engine's own totals at its end.
func (s *Sealer) settle() error {
	k := s.books
	fresh := map[uint32][]*sums{}
	for _, a := range k.accounts[s.known:] {
		fresh[a.Ledger] = append(fresh[a.Ledger], a)
	}
	for _, id := range k.ledgers {
		c := k.cursor(id)
		t, err := c.peek()
		if err != nil {
			return err
		}
		if t.Timestamp != 0 && t.Timestamp <= k.last {
			return ErrMismatch
		}
		if err := s.accounts(id, fresh[id]); err != nil {
			return err
		}
	}
	for _, a := range k.moved {
		if err := a.compare(s.Engine, k.last); err != nil {
			return err
		}
	}
	k.start = k.last
	return nil
}

// accounts compares the accounts that were added to a ledger in this segment.
func (s *Sealer) accounts(ledger uint32, want []*sums) error {
	from := s.books.start
	for s.books.last > from {
		rows, err := s.Engine.QueryAccounts(tb.QueryFilter{Ledger: ledger, TimestampMin: from + 1, TimestampMax: s.books.last, Limit: page})
		if err != nil {
			return ErrUnknown
		}
		for _, got := range rows {
			if len(want) == 0 || got.Timestamp <= from || !want[0].same(got) {
				return ErrMismatch
			}
			want, from = want[1:], got.Timestamp
		}
		if len(rows) < page {
			break
		}
	}
	if len(want) > 0 {
		return ErrMismatch
	}
	return nil
}

func (s *Sealer) signal() {
	if s.change != nil {
		close(s.change)
	}
	s.change = make(chan struct{})
}

// wrote reports a finished batch to the background work.
func (s *Sealer) wrote(number, count uint64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if number == s.written {
		return
	}
	s.written = number
	s.waiting, s.sum = append(s.waiting, written{number, count}), s.sum+count
	s.signal()
}

func (s *Sealer) compared(number uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = number
	for len(s.waiting) > 0 && s.waiting[0].number <= number {
		s.sum -= s.waiting[0].count
		s.waiting = s.waiting[1:]
	}
	s.signal()
}

func (s *Sealer) halted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped != nil
}

// Stop ends the customer's payments and sealing on this host. Reads go on.
func (s *Sealer) Stop(err error) {
	s.mu.Lock()
	first := s.stopped == nil
	if first {
		s.stopped = err
	}
	s.signal()
	s.mu.Unlock()
	if first && s.Stopped != nil {
		s.Stopped(err)
	}
}

// ready waits while too much is unchecked. It is false if the customer was
// stopped or the queue is closing.
func (s *Sealer) ready(ctx context.Context) bool {
	if s == nil {
		return true
	}
	instructions, batches := s.limits()
	for {
		s.mu.Lock()
		if s.change == nil {
			s.signal()
		}
		stopped, change := s.stopped != nil, s.change
		late := s.sum >= behind*instructions || s.written > s.done && s.written-s.done >= behind*batches
		s.mu.Unlock()
		if stopped || ctx.Err() != nil {
			return false
		}
		if !late {
			return true
		}
		select {
		case <-change:
		case <-ctx.Done():
		}
	}
}

// run seals in the background until the queue closes or something differs.
func (s *Sealer) run(ctx context.Context) {
	pause := s.Pause
	if pause == 0 {
		pause = time.Second
	}
	for ctx.Err() == nil && !s.halted() {
		s.mu.Lock()
		if s.change == nil {
			s.signal()
		}
		to, done, change := s.written, s.done, s.change
		s.mu.Unlock()
		if to <= done {
			select {
			case <-change:
			case <-ctx.Done():
			}
			continue
		}
		err := s.Advance(ctx, to)
		if err == ErrMismatch {
			s.Stop(err)
			return
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
		}
	}
}
