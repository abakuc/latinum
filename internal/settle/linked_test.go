package settle

import (
	"encoding/json"
	"errors"
	"github.com/abakuc/latinum/internal/book"
	tb "github.com/tigerbeetle/tigerbeetle-go"
	"os"
	"slices"
	"strings"
	"testing"
)

type replica struct {
	rows    []tb.Transfer
	creates int
	refuse  tb.CreateTransferStatus
}

func (r *replica) LookupTransfers([]tb.Uint128) ([]tb.Transfer, error) { return r.rows, nil }
func (r *replica) CreateTransfers(b []tb.Transfer) ([]tb.CreateTransferResult, error) {
	r.creates++
	results := make([]tb.CreateTransferResult, len(b))
	if r.refuse != 0 {
		for i := range results {
			results[i].Status = tb.TransferLinkedEventFailed
		}
		results[len(b)-1].Status = r.refuse
		return results, nil
	}
	r.rows = slices.Clone(b)
	for i := range r.rows {
		r.rows[i].Timestamp = uint64(i + 1)
		results[i] = tb.CreateTransferResult{Timestamp: uint64(i + 1), Status: tb.TransferCreated}
	}
	return results, nil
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

// A definite refusal is reported as Refused, not as a lost reply, and nothing is
// recorded as posted.
func TestLedgerRefusal(t *testing.T) {
	p, err := book.Build("north/eur7", book.Chart{"asset:cash": "asset", "liability:payable": "liability", "revenue:fee": "revenue"}, book.Request{Template: "split", Reference: "a", Postings: []book.Posting{{Debit: "asset:cash", Credit: "liability:payable", Amount: "10"}, {Debit: "asset:cash", Credit: "revenue:fee", Amount: "1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := Batches(p, "one", "seal")
	for _, status := range []tb.CreateTransferStatus{tb.TransferExceedsCredits, tb.TransferIDAlreadyFailed} {
		r := &replica{refuse: status}
		_, err := Ensure(r, h, false, nil)
		var refused *Refused
		if !errors.As(err, &refused) || refused.Status[len(h)-1] != status || len(r.rows) != 0 || r.creates != 1 {
			t.Fatalf("%v: got %v", status, err)
		}
		if errors.Is(err, ErrMismatch) {
			t.Fatal("refusal reported as a lost reply")
		}
	}
	if err := refusal(nil, 2); !errors.Is(err, ErrMismatch) {
		t.Fatal("missing results accepted")
	}
	if err := refusal([]tb.CreateTransferResult{{Status: tb.TransferExists}, {Status: tb.TransferCreated}}, 2); err != nil {
		t.Fatal("existing transfer treated as refusal", err)
	}
}

// The closure record names refusal statuses in a fixed snake-case form.
func TestRefusalCodes(t *testing.T) {
	r := &Refused{Status: []tb.CreateTransferStatus{tb.TransferLinkedEventFailed, tb.TransferExceedsCredits, tb.TransferIDAlreadyFailed, tb.TransferExceedsCredits}}
	got := strings.Join(r.Codes(), ",")
	if got != "linked_event_failed,exceeds_credits,id_already_failed" {
		t.Fatal(got)
	}
}

// Every create_transfers status name maps to the TigerBeetle snake-case name.
func TestRefusalCodeNames(t *testing.T) {
	raw, err := os.ReadFile("../../conformance/statuses.json")
	if err != nil {
		t.Fatal(err)
	}
	var inventory map[string]map[string]struct{ Name string }
	if err = json.Unmarshal(raw, &inventory); err != nil {
		t.Fatal(err)
	}
	rows := inventory["create_transfers"]
	if len(rows) < 40 {
		t.Fatal("inventory", len(rows))
	}
	for want, row := range rows {
		if got := snake(strings.TrimPrefix(row.Name, "Transfer")); got != want {
			t.Errorf("%s: got %s want %s", row.Name, got, want)
		}
	}
}
