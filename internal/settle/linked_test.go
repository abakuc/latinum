package settle

import (
	"github.com/abakuc/latinum/internal/book"
	tb "github.com/tigerbeetle/tigerbeetle-go"
	"slices"
	"testing"
)

type replica struct {
	rows    []tb.Transfer
	creates int
}

func (r *replica) LookupTransfers([]tb.Uint128) ([]tb.Transfer, error) { return r.rows, nil }
func (r *replica) CreateTransfers(b []tb.Transfer) ([]tb.CreateTransferResult, error) {
	r.creates++
	r.rows = slices.Clone(b)
	for i := range r.rows {
		r.rows[i].Timestamp = uint64(i + 1)
	}
	return nil, nil
}
func TestLinkedRecovery(t *testing.T) {
	p, err := book.Build("north/eur7", book.Chart{"asset:cash": "asset", "liability:payable": "liability", "revenue:fee": "revenue"}, book.Request{Template: "split", Reference: "a", Postings: []book.Posting{{Debit: "asset:cash", Credit: "liability:payable", Amount: "10"}, {Debit: "asset:cash", Credit: "revenue:fee", Amount: "1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, s := Batches(p, "one", "seal")
	for _, batch := range [][]tb.Transfer{h, s} {
		r := new(replica)
		if _, err = Ensure(r, batch, true, nil); err == nil {
			t.Fatal("missing confirmed batch")
		}
		if _, err = Ensure(r, batch, false, func(tb.Transfer) error { return ErrMismatch }); err == nil {
			t.Fatal("lost reply")
		}
		if _, err = Ensure(r, batch, false, nil); err != nil || r.creates != 1 {
			t.Fatal("duplicate send")
		}
		r.rows[1].Amount = tb.ToUint128(3)
		if _, err = Ensure(r, batch, false, nil); err == nil {
			t.Fatal("changed leg")
		}
		r.rows = r.rows[:1]
		if _, err = Ensure(r, batch, false, nil); err == nil || r.creates != 1 {
			t.Fatal("partial batch")
		}
	}
}
