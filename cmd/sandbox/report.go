package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/asset"
	"github.com/abakuc/latinum/internal/book"
	"github.com/abakuc/latinum/internal/settle"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

type balance struct {
	book.Account
	DebitsPending  string `json:"debitsPending"`
	CreditsPending string `json:"creditsPending"`
	Debits         string `json:"debits"`
	Credits        string `json:"credits"`
}
type entry struct {
	book.Posting
	Ledger           uint32 `json:"ledger"`
	Code             uint16 `json:"code"`
	ReservationFlags uint16 `json:"reservationFlags,omitempty"`
	SettlementFlags  uint16 `json:"settlementFlags"`
	DebitID          string `json:"debitId"`
	CreditID         string `json:"creditId"`
	TransferID       string `json:"transferId,omitempty"`
	Reservation      string `json:"reservationId,omitempty"`
	Settlement       string `json:"settlementId"`
	Timestamp        string `json:"timestamp"`
}

func chart(scope string, extra book.Chart) ([]book.Account, []tb.Account, error) {
	names, err := escrow.Accounts(scope, extra)
	if err != nil {
		return nil, nil, err
	}
	rows := accounts(ledger(scope))
	for _, a := range names[escrow.ReservedCount:] {
		n, _ := strconv.ParseUint(a.ID, 10, 64)
		rows = append(rows, tb.Account{ID: id(n), Ledger: ledger(scope), Code: 1, Flags: tb.AccountFlags{DebitsMustNotExceedCredits: a.Normal == "credit", CreditsMustNotExceedDebits: a.Normal == "debit"}.ToUint16()})
	}
	return names, rows, nil
}

func decimal(v uint64) string { return strconv.FormatUint(v, 10) }

func (w *worker) reconcile(ctx context.Context, s approval.State) (snapshot, error) {
	result := snapshot{Scope: s.Scope, Revision: s.Revision, History: []record{}}
	released, err := w.engine.Released(ctx, s)
	if err != nil {
		return result, err
	}
	names, a, err := chart(s.Scope, w.directory.Chart(s.Scope))
	if err != nil {
		return result, err
	}
	if w.readonly, err = w.older(a); err != nil {
		return result, err
	}
	if w.readonly {
		a = unprotect(a)
	}
	unit := asset.For(s.Scope)
	result.Currency, result.Scale = unit.Currency, unit.Scale
	funding := uint64(unit.Units) * 10000
	seed := tb.Transfer{ID: key(s.Scope, "opening", "seed"), DebitAccountID: a[escrow.Funding].ID, CreditAccountID: a[escrow.Held].ID, Amount: id(funding), Ledger: unit.ID, Code: 1}
	seed, err = w.ensure(seed)
	if err != nil {
		return result, err
	}
	result.FundingID = seed.ID.BigInt().String()
	result.Entries = []entry{{Ledger: seed.Ledger, Code: seed.Code, DebitID: seed.DebitAccountID.BigInt().String(), CreditID: seed.CreditAccountID.BigInt().String(), Posting: escrow.Seed(decimal(funding)), Settlement: result.FundingID, Timestamp: decimal(seed.Timestamp)}}
	for _, x := range released {
		if err = ctx.Err(); err != nil {
			return result, err
		}
		holds, posts := batches(s.Scope, x)
		amount := strconv.Itoa(int(x.Amount))
		legs := []book.Posting{escrow.Quick(amount)}
		if x.Plan != nil {
			legs = x.Plan.Postings
		}
		if approval.Closed(x) {
			// Recheck: a closed refusal must stay absent from the ledger. It
			// contributes nothing to any account and is reported as refused.
			if err = w.absent(append(holds, posts...)); err != nil {
				return result, err
			}
			result.History = append(result.History, record{Operation: x.ID, Payee: x.Payee, Amount: amount, Status: "refused", Legs: []entry{}})
			continue
		}
		if approval.DependsOnClosed(s, x) {
			// A refund or reversal of a closed refusal is never sent. It must be
			// closed in the same way before reconciliation passes it.
			return result, fmt.Errorf("%w: release %s depends on a closed refusal", mismatch, x.ID)
		}
		if _, err = w.batch(holds); err != nil {
			return result, err
		}
		settled, err := w.batch(posts)
		if err != nil {
			return result, err
		}
		lines := make([]entry, len(legs))
		for i, p := range legs {
			row := settled[i]
			lines[i] = entry{Posting: p, TransferID: x.ID, Reservation: holds[i].ID.BigInt().String(), Settlement: row.ID.BigInt().String(), Timestamp: decimal(row.Timestamp), Ledger: row.Ledger, Code: row.Code, ReservationFlags: holds[i].Flags, SettlementFlags: row.Flags, DebitID: row.DebitAccountID.BigInt().String(), CreditID: row.CreditAccountID.BigInt().String()}
		}
		result.Entries = append(result.Entries, lines...)
		result.History = append(result.History, record{Operation: x.ID, Payee: x.Payee, Amount: amount, Reservation: lines[0].Reservation, Settlement: lines[0].Settlement, Timestamp: lines[len(lines)-1].Timestamp, Legs: lines})
	}
	debits, credits := map[string]uint64{}, map[string]uint64{}
	for _, p := range result.Entries {
		n := uint64(book.Number(p.Amount))
		if p.TransferID == "" {
			n = funding
		}
		if n == 0 || ^uint64(0)-debits[p.Debit] < n || ^uint64(0)-credits[p.Credit] < n {
			return result, mismatch
		}
		debits[p.Debit] += n
		credits[p.Credit] += n
	}
	ids := make([]tb.Uint128, len(a))
	for i, v := range a {
		ids[i] = v.ID
	}
	got, err := w.client.LookupAccounts(ids)
	if err != nil {
		return result, err
	}
	if len(got) != len(a) {
		return result, mismatch
	}
	var d, c uint64
	for i, row := range got {
		name := names[i].Address
		a[i].Timestamp = row.Timestamp
		a[i].DebitsPosted = id(debits[name])
		a[i].CreditsPosted = id(credits[name])
		if row.Timestamp == 0 || a[i] != row || ^uint64(0)-d < debits[name] || ^uint64(0)-c < credits[name] {
			return result, mismatch
		}
		if minus(row, names[i].Normal) {
			return result, fmt.Errorf("%w: %s is in minus", mismatch, name)
		}
		d += debits[name]
		c += credits[name]
		result.Accounts = append(result.Accounts, balance{Account: names[i], Debits: decimal(debits[name]), Credits: decimal(credits[name]), DebitsPending: row.DebitsPending.BigInt().String(), CreditsPending: row.CreditsPending.BigInt().String()})
	}
	if d != c {
		return result, mismatch
	}
	result.Debits, result.Credits = decimal(d), decimal(c)
	result.Funding = got[escrow.Funding].DebitsPosted.BigInt().String()
	available := got[escrow.Held].CreditsPosted.BigInt()
	result.Available = available.Sub(available, got[escrow.Held].DebitsPosted.BigInt()).String()
	received := got[escrow.Beneficiary].CreditsPosted.BigInt()
	result.Received = received.Sub(received, got[escrow.Beneficiary].DebitsPosted.BigInt()).String()
	if w.stream != nil {
		result.Provider = w.stream.Profile
		result.Receipts = map[string]string{}
		for _, x := range result.Entries {
			for _, id := range []string{x.Reservation, x.Settlement} {
				if id != "" {
					result.Receipts[id] = w.stream.Receipt(id)
				}
			}
		}
	}
	result.Evidence = result.digest()
	result.AsOf = time.Now().UnixMilli()
	return result, nil
}

// batches derives a release's hold and post batches from its sealed item.
func batches(scope string, x approval.Item) ([]tb.Transfer, []tb.Transfer) {
	if x.Plan != nil {
		return settle.Batches(*x.Plan, x.ID, x.Seal)
	}
	hold, post := fields(scope, x)
	return []tb.Transfer{hold}, []tb.Transfer{post}
}

// absent looks up every ID with exact lookups and fails closed if any exists.
func (w *worker) absent(rows []tb.Transfer) error {
	for _, t := range rows {
		got, err := w.client.LookupTransfers([]tb.Uint128{t.ID})
		if err != nil {
			return err
		}
		if len(got) != 0 {
			return fmt.Errorf("%w: closed refusal %s exists in the ledger", mismatch, t.ID.BigInt().String())
		}
	}
	return nil
}
