// Package settle executes a complete, already authorised plan.
package settle

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/abakuc/latinum/internal/book"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

var ErrMismatch = errors.New("incomplete or different linked posting")

// Refused reports a batch that TigerBeetle answered with a definite refusal, such
// as exceeds_credits. Nothing was posted. Unlike a lost reply, sending the same
// batch again cannot succeed: a transient refusal marks the IDs as failed
// (id_already_failed), and any other refusal repeats. The caller must record the
// refusal and stop sending.
type Refused struct {
	Status []tb.CreateTransferStatus
}

func (r *Refused) Error() string {
	names := make([]string, len(r.Status))
	for i, s := range r.Status {
		names[i] = s.String()
	}
	return "ledger refused linked posting: " + strings.Join(names, ",")
}

// refusal returns the refusal in a create response, or nil when every transfer
// was created or already exists. Only an exact lookup closes the operation.
func refusal(results []tb.CreateTransferResult, n int) error {
	if len(results) != n {
		return ErrMismatch
	}
	refused := false
	status := make([]tb.CreateTransferStatus, n)
	for i, r := range results {
		status[i] = r.Status
		if r.Status != tb.TransferCreated && r.Status != tb.TransferExists {
			refused = true
		}
	}
	if refused {
		return &Refused{Status: status}
	}
	return nil
}

type Engine interface {
	LookupTransfers([]tb.Uint128) ([]tb.Transfer, error)
	CreateTransfers([]tb.Transfer) ([]tb.CreateTransferResult, error)
}

func ID(scope, operation, leg string) tb.Uint128 {
	h := sha256.Sum256([]byte("latinum/v1/" + scope + "/" + operation + "/" + leg))
	return tb.BytesToUint128([16]byte(h[:16]))
}

func Batches(p book.Plan, operation, seal string) ([]tb.Transfer, []tb.Transfer) {
	ids := map[string]tb.Uint128{}
	for _, a := range p.Accounts {
		n, _ := strconv.ParseUint(a.ID, 10, 64)
		ids[a.Address] = tb.ToUint128(n)
	}
	var holds, posts []tb.Transfer
	for i, x := range p.Postings {
		linked := i+1 < len(p.Postings)
		hold := tb.Transfer{ID: ID(p.Scope, operation, fmt.Sprintf("reserve-%d", i)), Ledger: p.Ledger, Code: 3,
			DebitAccountID: ids[x.Debit], CreditAccountID: ids[x.Credit], Amount: tb.ToUint128(uint64(book.Number(x.Amount))),
			UserData128: ID(p.Scope, seal, "seal"), Flags: tb.TransferFlags{Linked: linked, Pending: true}.ToUint16()}
		post := hold
		post.ID = ID(p.Scope, operation, fmt.Sprintf("settle-%d", i))
		post.PendingID = hold.ID
		post.Flags = tb.TransferFlags{Linked: linked, PostPendingTransfer: true}.ToUint16()
		holds = append(holds, hold)
		posts = append(posts, post)
	}
	return holds, posts
}

// Ensure accepts only all or none. The caller must journal the entire batch first.
// A confirmed batch cannot be recreated from an empty lookup.
func Ensure(client Engine, batch []tb.Transfer, confirmed bool, after func(tb.Transfer) error) ([]tb.Transfer, error) {
	if len(batch) == 0 || len(batch) > 16 {
		return nil, ErrMismatch
	}
	ids := make([]tb.Uint128, len(batch))
	for i, x := range batch {
		if x.TransferFlags().Linked != (i+1 < len(batch)) {
			return nil, ErrMismatch
		}
		ids[i] = x.ID
	}
	rows, err := client.LookupTransfers(ids)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 && !confirmed {
		results, err := client.CreateTransfers(batch)
		if err != nil {
			return nil, err
		}
		if err = refusal(results, len(batch)); err != nil {
			return nil, err
		}
		if after != nil {
			if err = after(batch[0]); err != nil {
				return nil, err
			}
		}
		rows, err = client.LookupTransfers(ids)
		if err != nil {
			return nil, err
		}
	}
	if len(rows) != len(batch) {
		return nil, ErrMismatch
	}
	for i, row := range rows {
		expected := batch[i]
		expected.Timestamp = row.Timestamp
		if row.Timestamp == 0 || row != expected {
			return nil, ErrMismatch
		}
	}
	return rows, nil
}
