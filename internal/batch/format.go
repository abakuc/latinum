// Package batch carries out numbered batches of instructions for one customer.
// See specs/scale. Records are created once and never changed, and no
// instruction reads the journal behind it.
package batch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const (
	// MaxInstructions and MaxBytes bound one batch. The smallest store takes 400 KB.
	MaxInstructions = 1000
	MaxBytes        = 256 << 10
	// MaxBatches is what fits the field that names the batch on each transfer.
	MaxBatches = 1<<32 - 1
)

// ErrUnknown means that the outcome is not known. The same instruction may be
// sent again. It never means that nothing happened.
var ErrUnknown = errors.New("unknown")

// ErrEngine means that the engine is not there or takes too few transfers in one
// request. Nothing was posted.
var ErrEngine = errors.New("engine unavailable or its request limit is too low")

// Instruction is one request. Its text is its identity.
type Instruction struct {
	SecondDebit  string `json:"secondDebit,omitempty"`
	SecondCredit string `json:"secondCredit,omitempty"`
	SecondAmount string `json:"secondAmount,omitempty"`
	Kind         string `json:"kind"`
	Request      string `json:"requestId"`
	Ledger       uint32 `json:"ledger"`
	Asset        string `json:"asset,omitempty"`
	Account      string `json:"account,omitempty"`
	Normal       string `json:"normal,omitempty"`
	Debit        string `json:"debit,omitempty"`
	Credit       string `json:"credit,omitempty"`
	Amount       string `json:"amount,omitempty"`
	Pending      string `json:"pendingId,omitempty"`
	// SettledAt is when the money moved in the outside world, for example at a
	// bank. The engine's own time says when it was recorded here. They differ
	// for imports and bank notices, and neither replaces the other.
	SettledAt string `json:"settledAt,omitempty"`
}

// Text is the identity of an instruction, for approvals.
func (i Instruction) Text() string { return i.text() }

func (i Instruction) text() string { b, _ := json.Marshal(i); return string(b) }

func (i Instruction) registration() bool { return i.Kind == "ledger" || i.Kind == "account" }

func (i Instruction) resolution() bool {
	return i.Kind == "post" || i.Kind == "partial" || i.Kind == "void"
}

// accounts names every account that the instruction itself names.
func (i Instruction) accounts() []string {
	switch i.Kind {
	case "transfer", "reserve":
		return []string{i.Debit, i.Credit}
	case "linked":
		return []string{i.Debit, i.Credit, i.SecondDebit, i.SecondCredit}
	}
	return nil
}

// exposure is what the hourly limit counts. A resolution spends nothing new.
func (i Instruction) exposure() *big.Int {
	sum := new(big.Int)
	if len(i.accounts()) > 0 {
		sum.Add(sum, number(i.Amount))
		if i.Kind == "linked" {
			sum.Add(sum, number(i.SecondAmount))
		}
	}
	return sum
}

var (
	nameRule   = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")
	unitRule   = regexp.MustCompile("^[A-Z][A-Z0-9]{1,15}$")
	amountRule = regexp.MustCompile("^[1-9][0-9]{0,28}$")
	// maxAmount keeps the totals of 100 million payments far below 2^128, so that
	// the engine can never report an overflow.
	maxAmount = new(big.Int).Lsh(big.NewInt(1), 96)
)

func number(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return new(big.Int)
	}
	return v
}

func amount(s string) bool { return amountRule.MatchString(s) && number(s).Cmp(maxAmount) <= 0 }

// settled returns the outside time in nanoseconds, or 0 if none was given. It is
// a UTC time in its one shortest form, or only a date if the source gave no
// time. A date counts from its start in UTC, and the instruction keeps the text,
// so that a date is never taken for a time.
func (i Instruction) settled() (uint64, bool) {
	if i.SettledAt == "" {
		return 0, true
	}
	form := time.RFC3339Nano
	if i.dateOnly() {
		form = time.DateOnly
	}
	t, err := time.Parse(form, i.SettledAt)
	if err != nil || t.UTC().Format(form) != i.SettledAt || t.Year() < 1970 || t.Year() > 2261 || t.UnixNano() <= 0 {
		return 0, false
	}
	return uint64(t.UnixNano()), true
}

func (i Instruction) dateOnly() bool { return len(i.SettledAt) == len(time.DateOnly) }

// ahead reports a settlement later than now. One minute allows for clocks. A
// date can begin 14 hours earlier in another time zone than it does in UTC.
func (i Instruction) ahead(now time.Time) bool {
	slack := time.Minute
	if i.dateOnly() {
		slack = 14 * time.Hour
	}
	at, _ := i.settled()
	return at > uint64(now.Add(slack).UnixNano())
}

// wellFormed checks one instruction by itself. Fields that its kind does not
// use must be empty.
func (i Instruction) wellFormed() bool {
	if i.Ledger < 65536 || !nameRule.MatchString(i.Request) {
		return false
	}
	want := Instruction{Kind: i.Kind, Request: i.Request, Ledger: i.Ledger}
	// Only an instruction that moves money can have been settled.
	switch i.Kind {
	case "transfer", "linked", "post", "partial":
		if _, ok := i.settled(); !ok {
			return false
		}
		want.SettledAt = i.SettledAt
	}
	move := func(debit, credit, n string) bool {
		return nameRule.MatchString(debit) && nameRule.MatchString(credit) && debit != credit && amount(n)
	}
	ok := false
	switch i.Kind {
	case "ledger":
		want.Asset = i.Asset
		ok = unitRule.MatchString(i.Asset)
	case "account":
		want.Account, want.Normal = i.Account, i.Normal
		ok = nameRule.MatchString(i.Account) && (i.Normal == "credit" || i.Normal == "debit")
	case "transfer", "reserve":
		want.Debit, want.Credit, want.Amount = i.Debit, i.Credit, i.Amount
		ok = move(i.Debit, i.Credit, i.Amount)
	case "linked":
		want.Debit, want.Credit, want.Amount = i.Debit, i.Credit, i.Amount
		want.SecondDebit, want.SecondCredit, want.SecondAmount = i.SecondDebit, i.SecondCredit, i.SecondAmount
		ok = move(i.Debit, i.Credit, i.Amount) && move(i.SecondDebit, i.SecondCredit, i.SecondAmount)
	case "partial":
		want.Pending, want.Amount = i.Pending, i.Amount
		ok = nameRule.MatchString(i.Pending) && amount(i.Amount)
	case "post", "void":
		want.Pending = i.Pending
		ok = nameRule.MatchString(i.Pending)
	}
	return ok && i == want
}

// Store holds immutable records. Create writes a record only if the key is
// free, and returns the value that the key holds afterwards. An error from
// Create means that the record may or may not exist.
type Store interface {
	Get(ctx context.Context, key string) (string, error)
	Create(ctx context.Context, key, value string) (string, error)
}

// Engine is the part of the TigerBeetle client that a writer uses.
type Engine interface {
	CreateAccounts([]tb.Account) ([]tb.CreateAccountResult, error)
	LookupAccounts([]tb.Uint128) ([]tb.Account, error)
	CreateTransfers([]tb.Transfer) ([]tb.CreateTransferResult, error)
	LookupTransfers([]tb.Uint128) ([]tb.Transfer, error)
	QueryTransfers(tb.QueryFilter) ([]tb.Transfer, error)
}

func hash(args ...any) [32]byte {
	b, _ := json.Marshal(append([]any{"latinum-batch-1"}, args...))
	return sha256.Sum256(b)
}

// Keys are hashes, so that records written in sequence are spread out.
func key(kind string, args ...any) string {
	return fmt.Sprintf("b1-%s-%x", kind, hash(append([]any{kind}, args...)...))
}

// AccountID is the engine's ID of an account.
func AccountID(tenant string, ledger uint32, name string) tb.Uint128 {
	return accountID(tenant, ledger, name)
}

// ReviewKey is where a used approval is kept. It is used up for every customer.
func ReviewKey(id string) string { return key("review", id) }

func engineID(args ...any) tb.Uint128 {
	sum := hash(args...)
	// Never zero and never the maximum, which the engine reserves.
	sum[15] = sum[15]&^64 | 128
	return tb.BytesToUint128([16]byte(sum[:16]))
}

// transferID depends only on the customer and the request, so one request ID
// has one effect on whatever ledger it names.
func transferID(tenant, request string, leg int) tb.Uint128 {
	return engineID("transfer", tenant, request, leg)
}
func accountID(tenant string, ledger uint32, name string) tb.Uint128 {
	return engineID("account", tenant, ledger, name)
}

const marker = "latinum-batch-1"

// oldSlot is where the format before batches keeps its first entry.
func oldSlot(tenant string) string {
	b, _ := json.Marshal([]any{tenant, 0})
	return fmt.Sprintf("reg-slot-%x", sha256.Sum256(append([]byte("ledger/"), b...)))
}

func digest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// mark is the digest that every transfer carries, to recognise a repeat.
func (i Instruction) mark() tb.Uint128 {
	sum := sha256.Sum256([]byte(i.text()))
	return tb.BytesToUint128([16]byte(sum[:16]))
}

// record is batch n as it is stored before the engine is asked.
type record struct {
	Tenant       string        `json:"tenant"`
	Number       uint64        `json:"batch"`
	Previous     string        `json:"previous"`
	Instructions []Instruction `json:"instructions"`
}

func (r record) text() string { b, _ := json.Marshal(r); return string(b) }

// readRecord accepts only the exact text that a writer produces.
func readRecord(text, tenant string, n uint64) (record, bool) {
	var r record
	if json.Unmarshal([]byte(text), &r) != nil || r.text() != text || r.Tenant != tenant || r.Number != n ||
		len(r.Instructions) == 0 || len(r.Instructions) > MaxInstructions || len(text) > MaxBytes {
		return record{}, false
	}
	for _, i := range r.Instructions {
		if !i.wellFormed() || i.registration() && len(r.Instructions) > 1 {
			return record{}, false
		}
	}
	return r, true
}

// Result is what the engine did with one instruction: one time for each
// transfer, or the reasons for a refusal.
type Result struct {
	Stamps []uint64 `json:"stamps,omitempty"`
	Codes  []string `json:"codes,omitempty"`
}

type outcome struct {
	Batch   string   `json:"batch"`
	Results []Result `json:"results"`
}

func (o outcome) text() string { b, _ := json.Marshal(o); return string(b) }

func readOutcome(text string, r record) (outcome, bool) {
	var o outcome
	if json.Unmarshal([]byte(text), &o) != nil || o.text() != text || o.Batch != digest(r.text()) || len(o.Results) != len(r.Instructions) {
		return outcome{}, false
	}
	last := uint64(0)
	for i, v := range o.Results {
		e := r.Instructions[i]
		legs := 1
		switch e.Kind {
		case "linked":
			legs = 2
		case "ledger":
			legs = 0 // The engine does not know about ledgers, so there is no time.
		}
		if len(v.Codes) > 0 {
			if len(v.Stamps) > 0 || !recordable(e, v.Codes) {
				return outcome{}, false
			}
			continue
		}
		if len(v.Stamps) != legs {
			return outcome{}, false
		}
		for _, s := range v.Stamps {
			if s <= last {
				return outcome{}, false
			}
			last = s
		}
	}
	return o, true
}

// refusal is stored under the request ID, because the engine keeps no transfer
// for it.
type refusal struct {
	Batch       uint64      `json:"batch"`
	Instruction Instruction `json:"instruction"`
	Codes       []string    `json:"codes"`
}

func (r refusal) text() string { b, _ := json.Marshal(r); return string(b) }

func readRefusal(text string) (refusal, bool) {
	var r refusal
	if json.Unmarshal([]byte(text), &r) != nil || r.text() != text || r.Batch == 0 || !recordable(r.Instruction, r.Codes) {
		return refusal{}, false
	}
	return r, true
}

const (
	linkedFailed  = "linked_event_failed"
	alreadyFailed = "id_already_failed"
	ledgerTaken   = "ledger_taken"
)

// Each status means that the engine evaluated this exact transfer, created
// nothing, and will answer in the same way again. Any other status is unknown.
var definite = map[tb.CreateTransferStatus]string{
	tb.TransferExceedsCredits:               "exceeds_credits",
	tb.TransferExceedsDebits:                "exceeds_debits",
	tb.TransferPendingTransferAlreadyPosted: "pending_transfer_already_posted",
	tb.TransferPendingTransferAlreadyVoided: "pending_transfer_already_voided",
	tb.TransferIDAlreadyFailed:              alreadyFailed,
}

// remembers lists the refusals after which the engine never accepts the same ID.
var remembers = map[string]bool{"exceeds_credits": true, "exceeds_debits": true, alreadyFailed: true}

func recordable(i Instruction, codes []string) bool {
	if i.registration() {
		return i.Kind == "ledger" && len(codes) == 1 && codes[0] == ledgerTaken
	}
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
	if i.Kind == "linked" {
		return len(codes) == 2 && causes == 1 && followers == 1
	}
	return len(codes) == 1 && causes == 1
}

func repeated(codes []string) bool { return strings.Contains(strings.Join(codes, ","), alreadyFailed) }
