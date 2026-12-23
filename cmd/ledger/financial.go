package main

import (
	"context"
	"math/big"
	"regexp"
	"slices"
	"strconv"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

var name = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")
var unit = regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$")
var integer = regexp.MustCompile("^[1-9][0-9]{0,38}$")

// Reject irrelevant fields, even on recovery. A normal side is a chart
// classification. It does not grant authority or impose a balance limit.
func valid(rows []record, e entry) bool {
	if e.Ledger < 65536 || !name.MatchString(e.Request) {
		return false
	}
	if e.Kind == "linked" {
		a, b := e.legs()
		return valid(rows, a) && valid(rows, b)
	}
	want := entry{Kind: e.Kind, Request: e.Request, Ledger: e.Ledger}
	var ledger, debit, credit, account, pending bool
	var held string
	for _, r := range rows {
		if r.Request == e.Request {
			return false
		}
		if r.Ledger != e.Ledger {
			continue
		}
		switch r.Kind {
		case "ledger":
			ledger = true
		case "account":
			debit = debit || r.Account == e.Debit
			credit = credit || r.Account == e.Credit
			account = account || r.Account == e.Account
		case "reserve":
			if r.Request == e.Pending {
				pending = true
				held = r.Amount
			}
		case "post", "void", "partial":
			if r.Pending == e.Pending {
				pending = false
			}
		}
	}
	if e.Kind == "ledger" {
		want.Asset = e.Asset
		return !ledger && unit.MatchString(e.Asset) && e == want
	}
	if !ledger {
		return false
	}
	switch e.Kind {
	case "account":
		want.Account = e.Account
		want.Normal = e.Normal
		return !account && name.MatchString(e.Account) && (e.Normal == "credit" || e.Normal == "debit") && e == want
	case "transfer", "reserve":
		want.Debit = e.Debit
		want.Credit = e.Credit
		want.Amount = e.Amount
		if !debit || !credit || e.Debit == e.Credit || !integer.MatchString(e.Amount) || e != want {
			return false
		}
		v, _ := new(big.Int).SetString(e.Amount, 10)
		return v.BitLen() <= 128
	case "partial":
		want.Pending = e.Pending
		want.Amount = e.Amount
		if !pending || e != want || !integer.MatchString(e.Amount) {
			return false
		}
		capture, _ := new(big.Int).SetString(e.Amount, 10)
		limit, ok := new(big.Int).SetString(held, 10)
		return ok && capture.Cmp(limit) < 0
	case "post", "void":
		want.Pending = e.Pending
		return pending && e == want
	}
	return false
}

func (e entry) legs() (entry, entry) {
	b := entry{Kind: "transfer", Request: e.Request, Ledger: e.Ledger, Debit: e.SecondDebit, Credit: e.SecondCredit, Amount: e.SecondAmount}
	e.Kind = "transfer"
	e.SecondDebit = ""
	e.SecondCredit = ""
	e.SecondAmount = ""
	return e, b
}
func (e entry) pair(tenant string, rows []record) []tb.Transfer {
	a, b := e.legs()
	x, y := a.transfer(tenant, rows), b.transfer(tenant, rows)
	x.Flags = tb.TransferFlags{Linked: true}.ToUint16()
	y.ID = engineID(tenant, e.Ledger, "second", e.Request)
	return []tb.Transfer{x, y}
}

func (e entry) account(tenant string) tb.Account {
	code := uint16(1)
	if e.Normal == "credit" {
		code = 2
	}
	return tb.Account{ID: engineID(tenant, e.Ledger, "account", e.Account), Ledger: e.Ledger, Code: code}
}
func (e entry) transfer(tenant string, rows []record) tb.Transfer {
	source := e
	flags := tb.TransferFlags{Pending: e.Kind == "reserve", PostPendingTransfer: e.Kind == "post" || e.Kind == "partial", VoidPendingTransfer: e.Kind == "void"}
	t := tb.Transfer{Ledger: e.Ledger, ID: engineID(tenant, e.Ledger, "transfer", e.Request), Flags: flags.ToUint16(), Code: 1}
	if e.Pending != "" {
		for _, r := range rows {
			if r.Request == e.Pending {
				source = r.entry
				break
			}
		}
		t.PendingID = engineID(tenant, e.Ledger, "transfer", e.Pending)
	}
	t.DebitAccountID = engineID(tenant, e.Ledger, "account", source.Debit)
	t.CreditAccountID = engineID(tenant, e.Ledger, "account", source.Credit)
	if e.Kind == "partial" {
		source.Amount = e.Amount
	}
	v, _ := new(big.Int).SetString(source.Amount, 10)
	t.Amount = tb.BigIntToUint128(v)
	return t
}

type reader interface {
	QueryAccounts(tb.QueryFilter) ([]tb.Account, error)
	QueryTransfers(tb.QueryFilter) ([]tb.Transfer, error)
}
type engine interface {
	reader
	CreateAccounts([]tb.Account) ([]tb.CreateAccountResult, error)
	CreateTransfers([]tb.Transfer) ([]tb.CreateTransferResult, error)
}

func dispatch(db engine, tenant string, prior []record, e entry) (uint64, error) {
	switch e.Kind {
	case "ledger":
		return 1, nil
	case "account":
		a, err := db.CreateAccounts([]tb.Account{e.account(tenant)})
		if err == nil && len(a) == 1 && (a[0].Status == tb.AccountCreated || a[0].Status == tb.AccountExists) && a[0].Timestamp != 0 {
			return a[0].Timestamp, nil
		}
	default:
		t, err := db.CreateTransfers([]tb.Transfer{e.transfer(tenant, prior)})
		if err == nil && len(t) == 1 && (t[0].Status == tb.TransferCreated || t[0].Status == tb.TransferExists) && t[0].Timestamp != 0 {
			return t[0].Timestamp, nil
		}
	}
	return 0, unknown
}

func (j journal) apply(ctx context.Context, db engine, e entry) error {
	rows, err := j.load(ctx)
	if err != nil {
		if len(rows) == 0 || rows[len(rows)-1].entry != e {
			return unknown
		}
		rows = rows[:len(rows)-1]
	} else {
		for _, r := range rows {
			if r.Request == e.Request {
				if r.entry == e {
					return nil
				}
				return conflict
			}
		}
		if !valid(rows, e) || len(rows) >= capacity {
			return conflict
		}
	}
	intent, id, slot := e.keys(j.tenant, len(rows))
	if v, err := j.read(ctx, id); err != nil {
		return unknown
	} else if v != "" {
		if original, readErr := j.read(ctx, intent); readErr != nil {
			return unknown
		} else if original != v || v != e.text() {
			return conflict
		}
	}
	if err := j.commit(ctx, intent, e.text(), id, slot); err != nil {
		return err
	}
	if e.Kind == "linked" {
		results, err := db.CreateTransfers(e.pair(j.tenant, rows))
		if err != nil || len(results) != 2 || results[0].Timestamp == 0 || results[1].Timestamp <= results[0].Timestamp {
			return unknown
		}
		for _, r := range results {
			if r.Status != tb.TransferCreated && r.Status != tb.TransferExists {
				return unknown
			}
		}
		return j.commit(ctx, key("done", intent, e.text()), strconv.FormatUint(results[0].Timestamp, 10)+","+strconv.FormatUint(results[1].Timestamp, 10))
	}
	stamp, err := dispatch(db, j.tenant, rows, e)
	if err != nil {
		return unknown
	}
	return j.commit(ctx, key("done", intent, e.text()), strconv.FormatUint(stamp, 10))
}

type totals struct {
	Account string `json:"account"`
	Normal  string `json:"normal"`
	DP      string `json:"debitsPosted"`
	CP      string `json:"creditsPosted"`
	DR      string `json:"debitsPending"`
	CR      string `json:"creditsPending"`
}
type snapshot struct {
	accounts  []tb.Account
	transfers []tb.Transfer
}

func observe(db reader, ledger uint32) (snapshot, error) {
	q := tb.QueryFilter{Ledger: ledger, Limit: 2*capacity + 1}
	a, err := db.QueryAccounts(q)
	if err != nil || len(a) > capacity {
		return snapshot{}, unknown
	}
	t, err := db.QueryTransfers(q)
	if err != nil || len(t) > 2*capacity {
		return snapshot{}, unknown
	}
	return snapshot{a, t}, nil
}
func (j journal) inspect(ctx context.Context, db reader, ledger uint32, rows []record) ([]totals, error) {
	a, err := observe(db, ledger)
	if err != nil {
		return nil, unknown
	}
	b, err := observe(db, ledger)
	if err != nil || !slices.Equal(a.accounts, b.accounts) || !slices.Equal(a.transfers, b.transfers) {
		return nil, unknown
	}
	if c, ok := j.db.(*prefixStore); ok {
		c.clear()
	}
	again, err := j.load(ctx)
	if err != nil || !slices.Equal(again, rows) {
		return nil, unknown
	}
	return compare(j.tenant, ledger, rows, a)
}

// Rebuild both sides from the journal. Compare full engine rows, including
// creation timestamps, so extra postings cannot hide behind a zero net change.
func compare(tenant string, ledger uint32, rows []record, s snapshot) ([]totals, error) {
	type balance struct{ dp, cp, dr, cr big.Int }
	positions := map[string]*balance{}
	accounts := []record{}
	index := 0
	for _, r := range rows {
		if r.Ledger != ledger || r.Kind == "ledger" {
			continue
		}
		if r.Kind == "account" {
			positions[r.Account] = new(balance)
			accounts = append(accounts, r)
			continue
		}
		if index >= len(s.transfers) {
			return nil, unknown
		}
		if r.Kind == "linked" {
			pair := r.pair(tenant, rows)
			pair[0].Timestamp = r.stamp
			pair[1].Timestamp = r.second
			if index+2 > len(s.transfers) || !slices.Equal(pair, s.transfers[index:index+2]) {
				return nil, mismatch
			}
			index += 2
			a, b := r.legs()
			for _, leg := range []entry{a, b} {
				v, _ := new(big.Int).SetString(leg.Amount, 10)
				d, c := positions[leg.Debit], positions[leg.Credit]
				d.dp.Add(&d.dp, v)
				c.cp.Add(&c.cp, v)
			}
			continue
		}
		expected := r.transfer(tenant, rows)
		expected.Timestamp = r.stamp
		if expected != s.transfers[index] {
			return nil, mismatch
		}
		index++
		source := r.entry
		if r.Pending != "" {
			for _, p := range rows {
				if p.Request == r.Pending {
					source = p.entry
					break
				}
			}
		}
		v, _ := new(big.Int).SetString(source.Amount, 10)
		d, c := positions[source.Debit], positions[source.Credit]
		if r.Kind == "reserve" {
			d.dr.Add(&d.dr, v)
			c.cr.Add(&c.cr, v)
		}
		if r.Kind == "void" || r.Kind == "post" || r.Kind == "partial" {
			d.dr.Sub(&d.dr, v)
			c.cr.Sub(&c.cr, v)
		}
		// A reduced post consumes the entire hold. Only the captured
		// portion enters posted totals. No second void or post is legal.
		if r.Kind == "partial" {
			v, _ = new(big.Int).SetString(r.Amount, 10)
		}
		if r.Kind == "transfer" || r.Kind == "post" || r.Kind == "partial" {
			d.dp.Add(&d.dp, v)
			c.cp.Add(&c.cp, v)
		}
	}
	if len(s.accounts) < len(accounts) {
		return nil, unknown
	}
	if len(s.accounts) != len(accounts) || len(s.transfers) != index {
		return nil, mismatch
	}
	result := []totals{}
	for i, r := range accounts {
		a := s.accounts[i]
		want := r.account(tenant)
		want.Timestamp = r.stamp
		v := positions[r.Account]
		if a.DebitsPosted.BigInt().Cmp(&v.dp) != 0 || a.CreditsPosted.BigInt().Cmp(&v.cp) != 0 ||
			a.DebitsPending.BigInt().Cmp(&v.dr) != 0 || a.CreditsPending.BigInt().Cmp(&v.cr) != 0 {
			return nil, mismatch
		}
		want.DebitsPosted = a.DebitsPosted
		want.CreditsPosted = a.CreditsPosted
		want.DebitsPending = a.DebitsPending
		want.CreditsPending = a.CreditsPending
		if a != want {
			return nil, mismatch
		}
		result = append(result, totals{r.Account, r.Normal, v.dp.String(), v.cp.String(), v.dr.String(), v.cr.String()})
	}
	return result, nil
}
