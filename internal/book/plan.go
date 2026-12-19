// Package book resolves a bounded posting plan without performing IO.
package book

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/abakuc/latinum/internal/asset"
)

type Chart map[string]string
type Account struct {
	Address string `json:"address"`
	Kind    string `json:"type"`
	Normal  string `json:"normal"`
	ID      string `json:"id"`
}
type Posting struct {
	Debit  string `json:"debit"`
	Credit string `json:"credit"`
	Amount string `json:"amount"`
}
type Request struct {
	Template  string            `json:"template"`
	Reference string            `json:"reference"`
	Original  string            `json:"original,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	Postings  []Posting         `json:"postings,omitempty"`
}
type Plan struct {
	Request
	Scope    string    `json:"scope"`
	Ledger   uint32    `json:"ledger"`
	Currency string    `json:"currency"`
	Scale    uint8     `json:"scale"`
	Revision int       `json:"templateRevision"`
	Accounts []Account `json:"accounts"`
	Amount   string    `json:"amount"`
}

var ErrPlan = errors.New("invalid posting plan")
var address = regexp.MustCompile("^[a-z][a-z0-9-]{0,23}(:[a-z0-9-]{1,24}){1,4}$")
var token = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,63}$")
var integer = regexp.MustCompile("^[1-9][0-9]{0,9}$")

// Address IDs depend only on the immutable scope and address. The high bit
// keeps them apart from the built-in accounts. Detect collisions on registration.
func Accounts(scope string, custom Chart) ([]Account, error) {
	l := asset.For(scope)
	if l.ID == 0 || len(custom) > 61 {
		return nil, ErrPlan
	}
	rows := []Account{
		{"funding", "asset", "debit", ""}, {"escrow", "liability", "credit", ""}, {"beneficiary", "liability", "credit", ""},
	}
	used := map[uint64]bool{}
	for i := range rows {
		rows[i].ID = strconv.FormatUint(uint64(l.ID)*10+uint64(i+1), 10)
	}
	for name, kind := range custom {
		if !address.MatchString(name) || len(name) > 64 || !slices.Contains([]string{"asset", "liability", "equity", "revenue", "expense"}, kind) {
			return nil, ErrPlan
		}
		normal := "credit"
		if kind == "asset" || kind == "expense" {
			normal = "debit"
		}
		sum := sha256.Sum256([]byte(name))
		// 47 address bits and 16 ledger bits in a separate namespace.
		id := uint64(1)<<63 | uint64(l.ID)<<47
		for i := range 6 {
			id |= (uint64(sum[i]) << uint(8*i)) & ((1 << 47) - 1)
		}
		if used[id] {
			return nil, ErrPlan
		}
		used[id] = true
		rows = append(rows, Account{name, kind, normal, strconv.FormatUint(id, 10)})
	}
	slices.SortFunc(rows[3:], func(a, b Account) int { return strings.Compare(a.Address, b.Address) })
	return rows, nil
}
func Number(s string) int64 {
	if !integer.MatchString(s) {
		return 0
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
func Hash(x any) string {
	b, err := json.Marshal(x)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Resolve builds an exact debit/credit list. Prior contains only committed
// releases, ordered by the serialised approval log.
func Resolve(scope string, chart Chart, r Request, prior map[string]Plan) (Plan, error) {
	bad := func() (Plan, error) { return Plan{}, ErrPlan }
	l := asset.For(scope)
	accounts, err := Accounts(scope, chart)
	if err != nil || l.Scale != 7 || !token.MatchString(r.Reference) || len(r.Metadata) > 8 {
		return bad()
	}
	for k, v := range r.Metadata {
		if !token.MatchString(k) || !token.MatchString(v) {
			return bad()
		}
	}
	for _, p := range prior {
		if p.Reference == r.Reference {
			return bad()
		}
	}
	n := len(r.Postings)
	switch r.Template {
	case "payment", "split":
		if r.Original != "" || n == 0 || n > 16 || (r.Template == "payment") != (n == 1) {
			return bad()
		}
		for _, p := range r.Postings {
			if p.Debit != "escrow" || p.Credit == "funding" || p.Debit == p.Credit {
				return bad()
			}
		}
	case "refund", "reversal":
		original, ok := prior[r.Original]
		if !ok || original.Original != "" || original.Scope != scope {
			return bad()
		}
		remaining := map[string]int64{}
		for _, p := range original.Postings {
			remaining[p.Credit] += Number(p.Amount)
		}
		for _, x := range prior {
			if x.Original == r.Original {
				for _, p := range x.Postings {
					remaining[p.Debit] -= Number(p.Amount)
				}
			}
		}
		if r.Template == "reversal" {
			if n != 0 {
				return bad()
			}
			for _, p := range original.Postings {
				if v := remaining[p.Credit]; v > 0 {
					r.Postings = append(r.Postings, Posting{p.Credit, "escrow", strconv.FormatInt(v, 10)})
					remaining[p.Credit] = 0
				}
			}
		} else {
			if n == 0 || n > 16 {
				return bad()
			}
			for _, p := range r.Postings {
				remaining[p.Debit] -= Number(p.Amount)
				if p.Credit != "escrow" || remaining[p.Debit] < 0 {
					return bad()
				}
			}
		}
	default:
		return bad()
	}
	var total int64
	touched := map[string]bool{}
	for _, p := range r.Postings {
		amount := Number(p.Amount)
		if amount <= 0 || p.Debit == p.Credit {
			return bad()
		}
		total += amount
		touched[p.Debit] = true
		touched[p.Credit] = true
	}
	if total <= 0 || total > int64(asset.Limit(scope)) {
		return bad()
	}
	plan := Plan{Request: r, Scope: scope, Ledger: l.ID, Currency: l.Currency, Scale: l.Scale, Revision: 1, Amount: strconv.FormatInt(total, 10)}
	for _, a := range accounts {
		if touched[a.Address] {
			if a.Normal != "credit" {
				return bad()
			}
			plan.Accounts = append(plan.Accounts, a)
		}
	}
	if len(plan.Accounts) != len(touched) {
		return bad()
	}
	// Own the entire plan even when a caller mutates the original request.
	b, _ := json.Marshal(plan)
	var copy Plan
	if json.Unmarshal(b, &copy) != nil {
		return bad()
	}
	return copy, nil
}
