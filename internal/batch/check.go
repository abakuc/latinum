package batch

import (
	"context"
	"encoding/json"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// A check runs the sealer's own comparison without writing. Where a sealer would
// store a record, a check reads the one that is there and must find the same.
type (
	readStore  struct{ Store }
	readEngine struct{ History }
)

func (s readStore) Create(ctx context.Context, key, _ string) (string, error) {
	return s.Get(ctx, key)
}
func (readEngine) CreateAccounts([]tb.Account) ([]tb.CreateAccountResult, error)    { return nil, nil }
func (readEngine) CreateTransfers([]tb.Transfer) ([]tb.CreateTransferResult, error) { return nil, nil }

func (v View) checker() *Sealer {
	return &Sealer{Tenant: v.Tenant, Store: readStore{v.Store}, Engine: readEngine{v.Engine}}
}

func final(err error) error {
	if err == errDamaged {
		return ErrMismatch
	}
	return err
}

// Quick compares one ledger from the last seal up to a batch, and every account
// with its sealed totals plus what moved since. It returns the number of that
// seal, or 0 if it compared everything. It does not reread what was sealed, so a
// change there is found by Full only.
func (v View) Quick(ctx context.Context, ledger uint32, to uint64) ([]Totals, uint64, error) {
	s := v.checker()
	n, err := search(s.has)
	if err != nil {
		return nil, 0, err
	}
	// The newest seal may cover batches after the chosen one.
	for err = s.openAt(ctx, n); err == nil && s.checked > to; err = s.openAt(ctx, n) {
		n--
	}
	if err != nil {
		return nil, 0, err
	}
	s.books.only = ledger
	if err := s.compare(ctx, to); err != nil {
		return nil, 0, final(err)
	}
	out, err := v.finish(ctx, s.books, ledger, to)
	return out, n, err
}

// finish compares the end of one ledger: nothing more in the engine up to there,
// and the engine's own totals of every account.
func (v View) finish(ctx context.Context, k *books, ledger uint32, to uint64) ([]Totals, error) {
	if err := v.later(ctx, ledger, to, k.last, k.cursor(ledger).from); err != nil {
		return nil, err
	}
	var accounts []*sums
	for _, a := range k.accounts {
		if a.Ledger == ledger {
			accounts = append(accounts, a)
		}
	}
	return v.balances(ledger, k.last, accounts)
}

// Mark is the place that a full check has reached. Marks are kept in a row, so a
// new host continues after the last verified seal. A mark is a note and not
// evidence: the engine holds no digest of it.
type Mark struct {
	Tenant string `json:"tenant"`
	Number uint64 `json:"mark"`
	Seal   uint64 `json:"seal"`   // the last verified seal
	Digest string `json:"digest"` // its digest
	Batch  uint64 `json:"batch"`  // the last compared batch
	Done   bool   `json:"done"`   // the check reached its end there
	// The last full check that finished, which may be this one.
	FinishedBatch uint64 `json:"finishedBatch,omitempty"`
	FinishedAt    string `json:"finishedAt,omitempty"`
}

func (v View) markKey(n uint64) string { return key("check", v.Tenant, n) }

// Checked returns the last mark, or an empty one.
func (v View) Checked(ctx context.Context) (Mark, error) {
	read := func(n uint64) (string, error) {
		text, err := v.Store.Get(ctx, v.markKey(n))
		if err != nil {
			return "", ErrUnknown
		}
		return text, nil
	}
	n, err := search(func(n uint64) (bool, error) { text, err := read(n); return text != "", err })
	if err != nil || n == 0 {
		return Mark{}, err
	}
	text, err := read(n)
	if err != nil {
		return Mark{}, err
	}
	var m Mark
	if json.Unmarshal([]byte(text), &m) != nil || m.Tenant != v.Tenant || m.Number != n {
		return Mark{}, ErrUnknown
	}
	return m, nil
}

// Full compares every batch from the first up to the given one, every ledger and
// account, every seal and the chain between them. It continues an unfinished
// check, unless fresh asks for the first batch. It changes nothing but its marks.
func (v View) Full(ctx context.Context, to uint64, fresh bool) (Mark, error) {
	last, err := v.Checked(ctx)
	if err != nil {
		return Mark{}, err
	}
	s := v.checker()
	start := uint64(0)
	if !fresh && !last.Done {
		start = last.Seal
	}
	if err := s.openAt(ctx, start); err != nil {
		return Mark{}, err
	}
	if start > 0 && (s.previous != last.Digest || s.checked > to) {
		// The note does not fit the seal, so it is worth nothing.
		if err := s.openAt(ctx, 0); err != nil {
			return Mark{}, err
		}
	}
	mark := func(done bool) error {
		m := Mark{v.Tenant, last.Number + 1, s.sealed, s.previous, s.checked, done, last.FinishedBatch, last.FinishedAt}
		if done {
			m.FinishedBatch, m.FinishedAt = s.checked, time.Now().UTC().Format(time.RFC3339)
		}
		raw, _ := json.Marshal(m)
		kept, err := v.Store.Create(ctx, v.markKey(m.Number), string(raw))
		if err != nil || kept != string(raw) {
			return ErrUnknown // Another host may be checking too.
		}
		last = m
		return nil
	}
	// An unfinished check is always noted, also before its first seal. So a host that
	// starts again knows of a check that was interrupted or found a difference.
	if fresh || last.Number == 0 || last.Done {
		if err := mark(false); err != nil {
			return Mark{}, err
		}
	}
	for {
		end, found, err := s.nextSeal(ctx, to)
		if err != nil {
			return Mark{}, err
		}
		if err := s.compare(ctx, end); err != nil {
			return Mark{}, final(err)
		}
		if !found {
			break
		}
		if err := s.close(ctx); err != nil {
			return Mark{}, err
		}
		if err := mark(false); err != nil {
			return Mark{}, err
		}
	}
	for _, id := range s.books.ledgers {
		if _, err := v.finish(ctx, s.books, id, to); err != nil {
			return Mark{}, err
		}
	}
	if err := mark(true); err != nil {
		return Mark{}, err
	}
	return last, nil
}

// nextSeal returns where the next seal ends, or the chosen batch if no seal ends
// before it.
func (s *Sealer) nextSeal(ctx context.Context, to uint64) (uint64, bool, error) {
	n := s.sealed + 1
	rows, err := s.witnessed(n)
	if err != nil || len(rows) == 0 {
		return to, false, err
	}
	text, err := s.Store.Get(ctx, s.sealKey(n))
	if err != nil {
		return 0, false, ErrUnknown
	}
	var c seal
	if !carries(rows, s.Tenant, n, digest(text)) || json.Unmarshal([]byte(text), &c) != nil || c.Last < s.first {
		return 0, false, ErrMismatch
	}
	if c.Last > to {
		return to, false, nil
	}
	return c.Last, true, nil
}
