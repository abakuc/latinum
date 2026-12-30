package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/asset"
	"github.com/abakuc/latinum/internal/cdc"
	"github.com/abakuc/latinum/internal/settle"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

var mismatch = errors.New("ledger discrepancy")

// beforeSend runs after an uncertain entry is journaled and before the batch is
// sent. Only crash tests set it.
var beforeSend func()
var id = tb.ToUint128

type worker struct {
	stream    *cdc.Stream
	directory approval.Directory
	db        *control
	client    tb.Client
	engine    *approval.Engine
	afterSend func(tb.Transfer) error
}
type record struct {
	Legs        []entry `json:"postings"`
	Operation   string  `json:"operation"`
	Payee       string  `json:"payee"`
	Amount      string  `json:"amount"`
	Reservation string  `json:"reservation,omitempty"`
	Settlement  string  `json:"settlement,omitempty"`
	Timestamp   string  `json:"timestamp,omitempty"`
	// Status is "refused" for a closed refusal, which has no postings and no IDs.
	Status string `json:"status,omitempty"`
}
type snapshot struct {
	Provider  string            `json:"provider,omitempty"`
	Receipts  map[string]string `json:"receipts,omitempty"`
	Accounts  []balance         `json:"accounts"`
	Entries   []entry           `json:"entries"`
	Debits    string            `json:"debits"`
	Credits   string            `json:"credits"`
	Currency  string            `json:"currency"`
	Scale     uint8             `json:"scale"`
	Funding   string            `json:"funding"`
	FundingID string            `json:"fundingId"`
	Scope     string            `json:"scope"`
	Revision  int64             `json:"revision"`
	AsOf      int64             `json:"asOf"`
	Available string            `json:"available"`
	Received  string            `json:"received"`
	History   []record          `json:"history"`
	Evidence  string            `json:"evidence"`
}

// This persistent ID namespace is independent of HTTP routes. Changing it would break recovery.
func key(scope, operation, leg string) tb.Uint128 {
	return settle.ID(scope, operation, leg)
}
func ledger(scope string) uint32 {
	return asset.For(scope).ID
}
func accounts(l uint32) []tb.Account {
	var a []tb.Account
	for i := uint64(1); i <= escrow.ReservedCount; i++ {
		a = append(a, tb.Account{ID: id(uint64(l)*10 + i), Ledger: l, Code: 1, Flags: tb.AccountFlags{DebitsMustNotExceedCredits: i == escrow.Held+1}.ToUint16()})
	}
	return a
}
func fields(scope string, x approval.Item) (tb.Transfer, tb.Transfer) {
	l := ledger(scope)
	a := accounts(l)
	hold := tb.Transfer{ID: key(scope, x.ID, "hold"), DebitAccountID: a[escrow.Held].ID, CreditAccountID: a[escrow.Beneficiary].ID, Amount: id(uint64(x.Amount)), UserData128: key(scope, x.Seal, "seal"), Ledger: l, Code: 2, Flags: tb.TransferFlags{Pending: true}.ToUint16()}
	post := hold
	post.ID = key(scope, x.ID, "post")
	post.PendingID = hold.ID
	post.Flags = tb.TransferFlags{PostPendingTransfer: true}.ToUint16()
	return hold, post
}

// Record uncertainty before network I/O. A positive create response alone
// never closes an operation. Only an exact lookup can do that.
func (w *worker) ensure(t tb.Transfer) (tb.Transfer, error) {
	rows, err := w.batch([]tb.Transfer{t})
	if err != nil {
		return t, err
	}
	return rows[0], nil
}
func (w *worker) batch(batch []tb.Transfer) ([]tb.Transfer, error) {
	token := batch[0].ID.BigInt().String()
	hasher := sha256.New()
	for _, t := range batch {
		for _, v := range []tb.Uint128{t.ID, t.DebitAccountID, t.CreditAccountID, t.Amount, t.PendingID, t.UserData128} {
			raw := v.Bytes()
			hasher.Write(raw[:])
		}
		for _, v := range []uint64{t.UserData64, uint64(t.UserData32), uint64(t.Timeout), uint64(t.Ledger), uint64(t.Code), uint64(t.Flags)} {
			hasher.Write(binary.LittleEndian.AppendUint64(nil, v))
		}
	}
	payload := fmt.Sprintf("%x", hasher.Sum(nil))
	phase, err := w.db.journal(token, payload)
	if err != nil {
		return nil, err
	}
	if phase == "refused" {
		// Recorded refusal: never send this batch again. The scope stays failed closed
		// until an operator resolves the release.
		return nil, fmt.Errorf("%w: batch %s was refused by the ledger", mismatch, token)
	}
	if phase != "unknown" && phase != "confirmed" {
		return nil, mismatch
	}
	if w.stream != nil && phase == "unknown" {
		if err = w.stream.Put("batch-"+token, payload, "outbox-"); err != nil {
			return nil, err
		}
	}
	if beforeSend != nil && phase == "unknown" {
		beforeSend()
	}
	rows, err := settle.Ensure(w.client, batch, phase == "confirmed", w.afterSend)
	var refused *settle.Refused
	if errors.As(err, &refused) {
		// A definite refusal posted nothing. Record it durably so the worker stops
		// retrying a batch that cannot succeed.
		if uerr := w.db.refuse(token, payload, refused.Codes()); uerr != nil {
			return nil, uerr
		}
		return nil, fmt.Errorf("%w: batch %s: %v", mismatch, token, err)
	}
	if err != nil {
		return nil, err
	}
	if w.stream != nil {
		for _, row := range rows {
			if err = w.stream.Verify(row); err != nil {
				return nil, err
			}
		}
	}
	if phase == "unknown" {
		err = w.db.settle(token, payload, "confirmed")
	}
	return rows, err
}
func (w *worker) sync(ctx context.Context, scope string) error {
	version, body, err := w.db.latest(ctx, scope)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var s approval.State
	if json.Unmarshal([]byte(body), &s) != nil || s.Scope != scope || s.Revision != version {
		return mismatch
	}
	if w.stream != nil && len(s.Outbox) > 0 {
		if _, err = w.engine.Released(ctx, s); err != nil {
			return err
		}
		for _, intent := range s.Outbox {
			key := "release-" + strconv.FormatUint(uint64(ledger(scope)), 10) + "-" + intent.ID
			if err = w.stream.Put(key, intent.Seal, "outbox-"); err != nil {
				return err
			}
		}
	}
	result, err := w.reconcile(ctx, s)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return w.db.store(scope, version, string(encoded))
}

// Exclude the poll time so that a restart can reproduce the comparison.
func (s snapshot) digest() string {
	s.AsOf = 0
	s.Evidence = ""
	data, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
