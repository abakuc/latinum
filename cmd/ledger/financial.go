package main

import (
	"context"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

var name = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")
var unit = regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$")
var integer = regexp.MustCompile("^[1-9][0-9]{0,38}$")

// Reject irrelevant fields, even on recovery. A normal side does not grant
// authority. The engine keeps a protected account out of minus on that side.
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
			if r.Request == e.Pending && r.codes == "" {
				pending = true
				held = r.Amount
			}
		case "post", "void", "partial":
			if r.Pending == e.Pending && r.codes == "" {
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

// usable reports whether a new transfer or hold names only protected accounts.
// Accounts created before protection stay readable, and their existing holds can
// be resolved. An instruction already claimed for them can still be recovered.
func usable(rows []record, e entry) bool {
	if e.Kind != "transfer" && e.Kind != "reserve" && e.Kind != "linked" {
		return true
	}
	for _, r := range rows {
		if r.Kind == "account" && r.Ledger == e.Ledger && !r.protected &&
			(r.Account == e.Debit || r.Account == e.Credit || e.Kind == "linked" && (r.Account == e.SecondDebit || r.Account == e.SecondCredit)) {
			return false
		}
	}
	return true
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
	flags := tb.AccountFlags{DebitsMustNotExceedCredits: e.Normal == "credit", CreditsMustNotExceedDebits: e.Normal == "debit"}
	return tb.Account{ID: engineID(tenant, e.Ledger, "account", e.Account), Ledger: e.Ledger, Code: code, Flags: flags.ToUint16()}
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
	LookupAccounts([]tb.Uint128) ([]tb.Account, error)
	LookupTransfers([]tb.Uint128) ([]tb.Transfer, error)
	CreateAccounts([]tb.Account) ([]tb.CreateAccountResult, error)
	CreateTransfers([]tb.Transfer) ([]tb.CreateTransferResult, error)
}

// register creates an account and reads it back. The protected mark is recorded
// only when the engine's own record has the exact flag. An account left behind
// by an older host has no flag and stays unprotected.
func register(db engine, tenant string, e entry) (string, error) {
	want := e.account(tenant)
	if results, err := db.CreateAccounts([]tb.Account{want}); err != nil || len(results) != 1 {
		return "", unknown
	}
	got, err := db.LookupAccounts([]tb.Uint128{want.ID})
	if err != nil || len(got) != 1 || got[0].Timestamp == 0 {
		return "", unknown
	}
	// No transfer can name the account before it is recorded, so every other
	// field must be exactly as sent, including zero totals.
	want.Timestamp = got[0].Timestamp
	stamp := strconv.FormatUint(want.Timestamp, 10)
	if got[0] == want {
		return stamp + protectedMark, nil
	}
	want.Flags = 0
	if got[0] == want {
		return stamp, nil
	}
	return "", unknown
}

// Each status means that the engine evaluated this exact instruction and
// created nothing. Any status not listed here leaves the outcome unknown.
var definite = map[tb.CreateTransferStatus]string{
	tb.TransferExceedsCredits:          "exceeds_credits",
	tb.TransferExceedsDebits:           "exceeds_debits",
	tb.TransferOverflowsDebits:         "overflows_debits",
	tb.TransferOverflowsCredits:        "overflows_credits",
	tb.TransferOverflowsDebitsPending:  "overflows_debits_pending",
	tb.TransferOverflowsCreditsPending: "overflows_credits_pending",
	tb.TransferOverflowsDebitsPosted:   "overflows_debits_posted",
	tb.TransferOverflowsCreditsPosted:  "overflows_credits_posted",
	tb.TransferIDAlreadyFailed:         "id_already_failed",
}

const linkedFailed = "linked_event_failed"

// refusal returns the codes of a definite refusal of n transfers, or nothing.
// In a linked pair exactly one leg has a cause and the other failed with it.
func refusal(results []tb.CreateTransferResult, n int) string {
	if len(results) != n {
		return ""
	}
	codes := make([]string, n)
	for i, r := range results {
		codes[i] = definite[r.Status]
		if r.Status == tb.TransferLinkedEventFailed {
			codes[i] = linkedFailed
		}
	}
	text := strings.Join(codes, ",")
	if !recordable(text, n == 2) {
		return ""
	}
	return text
}

// recordable accepts exactly the codes that refusal can write.
func recordable(text string, linked bool) bool {
	codes := strings.Split(text, ",")
	causes, followers := 0, 0
	for _, c := range codes {
		if c == linkedFailed {
			followers++
		}
		for _, known := range definite {
			if c == known {
				causes++
			}
		}
	}
	if linked {
		return len(codes) == 2 && causes == 1 && followers == 1
	}
	return len(codes) == 1 && causes == 1
}

// storedPair returns the engine's own times for a pair that it already holds.
// Both halves must be there, in order, with every field as sent.
func storedPair(db engine, batch []tb.Transfer, ids []tb.Uint128) (string, error) {
	found, err := db.LookupTransfers(ids)
	if err != nil || len(found) != 2 {
		return "", unknown
	}
	for i, want := range batch {
		want.Timestamp = found[i].Timestamp
		if found[i] != want {
			return "", unknown
		}
	}
	if found[0].Timestamp == 0 || found[1].Timestamp <= found[0].Timestamp {
		return "", unknown
	}
	return strconv.FormatUint(found[0].Timestamp, 10) + "," + strconv.FormatUint(found[1].Timestamp, 10), nil
}

// dispatch returns the exact result to record for one claimed instruction.
func dispatch(db engine, tenant string, prior []record, e entry) (string, error) {
	switch e.Kind {
	case "ledger":
		return "1", nil
	case "account":
		return register(db, tenant, e)
	}
	batch := []tb.Transfer{}
	if e.Kind == "linked" {
		batch = e.pair(tenant, prior)
	} else {
		batch = append(batch, e.transfer(tenant, prior))
	}
	ids := make([]tb.Uint128, len(batch))
	for i, t := range batch {
		ids[i] = t.ID
	}
	results, err := db.CreateTransfers(batch)
	if err != nil || len(results) != len(batch) {
		return "", unknown
	}
	if codes := refusal(results, len(batch)); codes != "" {
		// A refusal is final only while none of its transfers exists.
		if found, err := db.LookupTransfers(ids); err != nil || len(found) != 0 {
			return "", unknown
		}
		return refusedMark + codes, nil
	}
	// An exact retry of a stored pair stops at its first half, so the engine
	// answers exists and linked_event_failed. The answer alone does not show that
	// the second half exists.
	if len(batch) == 2 && results[0].Status == tb.TransferExists && results[1].Status == tb.TransferLinkedEventFailed {
		return storedPair(db, batch, ids)
	}
	stamps := make([]string, len(results))
	last := uint64(0)
	for i, r := range results {
		if r.Status != tb.TransferCreated && r.Status != tb.TransferExists || r.Timestamp <= last {
			return "", unknown
		}
		last = r.Timestamp
		stamps[i] = strconv.FormatUint(last, 10)
	}
	return strings.Join(stamps, ","), nil
}

func (j journal) apply(ctx context.Context, db engine, e entry) error {
	rows, err := j.load(ctx)
	lap("applyLoad")
	lapStore("applyLoad")
	lapRows = len(rows)
	if err != nil {
		if len(rows) == 0 || rows[len(rows)-1].entry != e {
			return unknown
		}
		rows = rows[:len(rows)-1]
	} else {
		for _, r := range rows {
			if r.Request == e.Request {
				if r.entry == e {
					if r.codes != "" {
						return refused
					}
					return nil
				}
				return conflict
			}
		}
		if !valid(rows, e) || !usable(rows, e) || len(rows) >= capacity {
			return conflict
		}
	}
	intent, id, slot := e.keys(j.tenant, len(rows))
	lap("applyValid")
	v, err := j.read(ctx, id)
	lap("identityRead")
	if err != nil {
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
	lap("claim")
	result, err := dispatch(db, j.tenant, rows, e)
	lap("engine")
	if err != nil {
		return unknown
	}
	if err := j.commit(ctx, key("done", intent, e.text()), result); err != nil {
		return err
	}
	if strings.HasPrefix(result, refusedMark) {
		return refused
	}
	return nil
}

// minus evaluates the rule from the engine's own totals, independently of the
// flag and the journal. Money held counts as spent.
func minus(a tb.Account, normal string) bool {
	own, spent, held := a.CreditsPosted, a.DebitsPosted, a.DebitsPending
	if normal == "debit" {
		own, spent, held = a.DebitsPosted, a.CreditsPosted, a.CreditsPending
	}
	return new(big.Int).Add(spent.BigInt(), held.BigInt()).Cmp(own.BigInt()) > 0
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
		// A refused instruction has no transfer. One that exists is left over
		// below and reported as a mismatch.
		if r.codes != "" {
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
		if !r.protected {
			want.Flags = 0
		}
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
		if minus(a, r.Normal) {
			return nil, mismatch
		}
		result = append(result, totals{r.Account, r.Normal, v.dp.String(), v.cp.String(), v.dr.String(), v.cr.String()})
	}
	return result, nil
}
