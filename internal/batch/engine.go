package batch

import (
	"context"
	"strconv"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// post sends every transfer of a batch in one request and reads each answer.
func (w *Writer) post(r record) ([]Result, error) {
	rows, err := w.build(r)
	if err != nil {
		return nil, err
	}
	answers, err := w.Engine.CreateTransfers(rows)
	if err != nil || len(answers) != len(rows) {
		return nil, ErrUnknown
	}
	results := make([]Result, len(r.Instructions))
	var check []tb.Uint128
	at := 0
	for i, e := range r.Instructions {
		legs := 1
		if e.Kind == "linked" {
			legs = 2
		}
		mine, sent := answers[at:at+legs], rows[at:at+legs]
		at += legs
		// The engine stops an exact retry of a stored pair at its first half.
		if legs == 2 && mine[0].Status == tb.TransferExists && mine[1].Status == tb.TransferLinkedEventFailed {
			if results[i], err = w.stored(sent); err != nil {
				return nil, err
			}
			continue
		}
		codes := make([]string, legs)
		stamps := make([]uint64, 0, legs)
		for k, a := range mine {
			switch a.Status {
			case tb.TransferCreated, tb.TransferExists:
				stamps = append(stamps, a.Timestamp)
			case tb.TransferLinkedEventFailed:
				codes[k] = linkedFailed
			default:
				codes[k] = definite[a.Status]
			}
		}
		if len(stamps) == legs {
			results[i].Stamps = stamps
			continue
		}
		if len(stamps) != 0 || !recordable(e, codes) {
			return nil, ErrUnknown
		}
		results[i].Codes = codes
		for _, t := range sent {
			check = append(check, t.ID)
		}
	}
	// A refusal is final only while none of its transfers exists.
	if len(check) > 0 {
		if found, err := w.transfers(check); err != nil || len(found) != 0 {
			return nil, ErrUnknown
		}
	}
	return results, nil
}

// spend uses up the request ID of a refused instruction. The engine remembers
// an ID only after some refusals. After the others the same ID could still post
// other terms. A transfer from an account that never exists fails for a reason
// that the engine does remember, and moves nothing.
func (w *Writer) spend(refused []refusal) error {
	var rows []tb.Transfer
	for _, r := range refused {
		if remembers[r.Codes[0]] {
			continue
		}
		rows = append(rows, tb.Transfer{
			ID: transferID(w.Tenant, r.Instruction.Request, 0), Ledger: r.Instruction.Ledger, Code: 1, Amount: tb.ToUint128(1),
			DebitAccountID: engineID("nobody", 1), CreditAccountID: engineID("nobody", 2),
		})
	}
	if len(rows) == 0 {
		return nil
	}
	answers, err := w.Engine.CreateTransfers(rows)
	if err != nil || len(answers) != len(rows) {
		return ErrUnknown
	}
	for _, a := range answers {
		if a.Status != tb.TransferDebitAccountNotFound && a.Status != tb.TransferIDAlreadyFailed {
			return ErrUnknown
		}
	}
	return nil
}

// build derives the transfers from the stored batch alone, so that sending it
// again sends the same. A resolution takes its accounts from the hold.
func (w *Writer) build(r record) ([]tb.Transfer, error) {
	var holds []tb.Uint128
	for _, e := range r.Instructions {
		if e.resolution() {
			holds = append(holds, transferID(w.Tenant, e.Pending, 0))
		}
	}
	found, err := w.transfers(holds)
	if err != nil {
		return nil, err
	}
	rows := make([]tb.Transfer, 0, len(r.Instructions)+1)
	for _, e := range r.Instructions {
		hold, ok := found[transferID(w.Tenant, e.Pending, 0)]
		if e.resolution() && !ok {
			return nil, ErrUnknown
		}
		rows = append(rows, e.transfers(w.Tenant, r.Number, hold)...)
	}
	return rows, nil
}

// transfers is what an instruction of batch n asks of the engine. Only a
// resolution needs the hold.
func (e Instruction) transfers(tenant string, n uint64, hold tb.Transfer) []tb.Transfer {
	settled, _ := e.settled()
	t := tb.Transfer{
		ID: transferID(tenant, e.Request, 0), Ledger: e.Ledger, Code: 1,
		UserData128: e.mark(), UserData64: settled, UserData32: uint32(n),
	}
	if e.resolution() {
		t.PendingID, t.DebitAccountID, t.CreditAccountID, t.Amount = hold.ID, hold.DebitAccountID, hold.CreditAccountID, hold.Amount
		if e.Kind == "partial" {
			t.Amount = tb.BigIntToUint128(number(e.Amount))
		}
		t.Flags = tb.TransferFlags{PostPendingTransfer: e.Kind != "void", VoidPendingTransfer: e.Kind == "void"}.ToUint16()
		return []tb.Transfer{t}
	}
	t.DebitAccountID, t.CreditAccountID = accountID(tenant, e.Ledger, e.Debit), accountID(tenant, e.Ledger, e.Credit)
	t.Amount = tb.BigIntToUint128(number(e.Amount))
	t.Flags = tb.TransferFlags{Pending: e.Kind == "reserve", Linked: e.Kind == "linked"}.ToUint16()
	if e.Kind != "linked" {
		return []tb.Transfer{t}
	}
	second := t
	second.ID, second.Flags = transferID(tenant, e.Request, 1), 0
	second.DebitAccountID, second.CreditAccountID = accountID(tenant, e.Ledger, e.SecondDebit), accountID(tenant, e.Ledger, e.SecondCredit)
	second.Amount = tb.BigIntToUint128(number(e.SecondAmount))
	return []tb.Transfer{t, second}
}

// stored returns the engine's times for a pair that it already holds. Both
// halves must be there with every field as sent.
func (w *Writer) stored(sent []tb.Transfer) (Result, error) {
	found, err := w.transfers([]tb.Uint128{sent[0].ID, sent[1].ID})
	if err != nil {
		return Result{}, err
	}
	var out Result
	for _, want := range sent {
		got, ok := found[want.ID]
		want.Timestamp = got.Timestamp
		if !ok || got != want || got.Timestamp == 0 {
			return Result{}, ErrUnknown
		}
		out.Stamps = append(out.Stamps, got.Timestamp)
	}
	return out, nil
}

// register adds a ledger or an account, in a batch of its own.
func (w *Writer) register(ctx context.Context, e Instruction) ([]Answer, error) {
	conflict := []Answer{{Outcome: Conflict}}
	name := ledgerKey(e.Ledger)
	if e.Kind == "account" {
		name = w.accountKey(e.Ledger, e.Account)
	}
	byRequest, err := w.Store.Get(ctx, w.registeredKey(e.Request))
	if err != nil {
		return nil, ErrUnknown
	}
	byName, err := w.Store.Get(ctx, name)
	if err != nil {
		return nil, ErrUnknown
	}
	owned := w.owned(e)
	if byRequest != "" || byName != "" {
		if byRequest == e.text() && byName == owned {
			return []Answer{{Outcome: Done}}, nil
		}
		return conflict, nil
	}
	if e.Kind == "account" {
		mine := false
		for _, id := range w.ledgers {
			mine = mine || id == e.Ledger
		}
		if !mine {
			return conflict, nil
		}
	}
	o, err := w.claim(ctx, record{Tenant: w.Tenant, Number: w.number + 1, Previous: w.previous, Instructions: []Instruction{e}})
	if err != nil {
		return nil, err
	}
	if len(o.Results[0].Codes) > 0 {
		return conflict, nil
	}
	return []Answer{{Outcome: Done}}, nil
}

// owned is the record under the name. A ledger belongs to one customer, and
// ledger names are shared by all of them.
func (w *Writer) owned(e Instruction) string {
	if e.Kind == "ledger" {
		return strconv.Quote(w.Tenant) + e.text()
	}
	return e.text()
}

func (w *Writer) enrol(ctx context.Context, e Instruction) ([]Result, error) {
	if e.Kind == "ledger" {
		owned := w.owned(e)
		got, err := w.Store.Create(ctx, ledgerKey(e.Ledger), owned)
		if err != nil {
			return nil, ErrUnknown
		}
		if got != owned {
			return []Result{{Codes: []string{ledgerTaken}}}, nil
		}
		listed := false
		for _, id := range w.ledgers {
			listed = listed || id == e.Ledger
		}
		if !listed {
			if err := w.put(ctx, w.listKey(len(w.ledgers)), strconv.FormatUint(uint64(e.Ledger), 10)); err != nil {
				return nil, err
			}
			w.ledgers = append(w.ledgers, e.Ledger)
		}
		return []Result{{}}, w.put(ctx, w.registeredKey(e.Request), e.text())
	}
	want := e.account(w.Tenant, w.number)
	if answers, err := w.Engine.CreateAccounts([]tb.Account{want}); err != nil || len(answers) != 1 {
		return nil, ErrUnknown
	}
	got, err := w.Engine.LookupAccounts([]tb.Uint128{want.ID})
	if err != nil || len(got) != 1 || got[0].Timestamp == 0 {
		return nil, ErrUnknown
	}
	// No transfer can name the account before it is recorded, so every other
	// field must be exactly as sent, including zero totals.
	want.Timestamp = got[0].Timestamp
	if got[0] != want {
		return nil, ErrUnknown
	}
	if err := w.put(ctx, w.accountKey(e.Ledger, e.Account), e.text()); err != nil {
		return nil, err
	}
	return []Result{{Stamps: []uint64{want.Timestamp}}}, w.put(ctx, w.registeredKey(e.Request), e.text())
}

func (e Instruction) account(tenant string, n uint64) tb.Account {
	a := tb.Account{ID: accountID(tenant, e.Ledger, e.Account), Ledger: e.Ledger, Code: 1, UserData128: e.mark(), UserData32: uint32(n)}
	if e.Normal == "credit" {
		a.Code = 2
	}
	a.Flags = tb.AccountFlags{DebitsMustNotExceedCredits: e.Normal == "credit", CreditsMustNotExceedDebits: e.Normal == "debit", History: true}.ToUint16()
	return a
}
