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

// Slot describes a historical address with a position-based ID. Only a
// pinned compatibility adapter supplies slots. New charts need none.
type Slot struct{ Address, Kind string }

var slotName = regexp.MustCompile("^[a-z][a-z0-9-]{0,23}$")

func side(kind string) string {
	switch kind {
	case "asset", "expense":
		return "debit"
	case "liability", "revenue", "equity":
		return "credit"
	}
	return ""
}

// Accounts derives a deterministic chart without any implicit accounts.
// The low ID namespace reserves positions 1 through 9 for historical rows.
func Accounts(scope string, custom Chart, slots ...Slot) ([]Account, error) {
	l := asset.For(scope)
	if l.ID == 0 || len(slots) > 9 || len(custom) > 61 || len(slots)+len(custom) > 64 {
		return nil, ErrPlan
	}
	rows := make([]Account, 0, len(custom)+len(slots))
	used := map[uint64]bool{}
	names := map[string]bool{}
	for i, s := range slots {
		normal := side(s.Kind)
		if normal == "" || !slotName.MatchString(s.Address) || names[s.Address] {
			return nil, ErrPlan
		}
		names[s.Address] = true
		rows = append(rows, Account{s.Address, s.Kind, normal, strconv.FormatUint(uint64(l.ID)*10+uint64(i+1), 10)})
	}
	for name, kind := range custom {
		normal := side(kind)
		if !address.MatchString(name) || len(name) > 64 || normal == "" {
			return nil, ErrPlan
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
	slices.SortFunc(rows[len(slots):], func(a, b Account) int { return strings.Compare(a.Address, b.Address) })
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

// Build validates financial structure after a trusted adapter expands an
// instruction. A plan is a proposal and conveys no execution authority.
func Build(scope string, chart Chart, r Request, prior map[string]Plan, slots ...Slot) (Plan, error) {
	if len(r.Postings) == 0 || len(r.Postings) > 16 || !token.MatchString(r.Template) {
		return Plan{}, ErrPlan
	}
	bad := func() (Plan, error) { return Plan{}, ErrPlan }
	l := asset.For(scope)
	accounts, err := Accounts(scope, chart, slots...)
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
