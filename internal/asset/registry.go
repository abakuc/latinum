// Package asset binds immutable ledger identities to units. Never reuse an ID.
package asset

import "strings"

type Ledger struct {
	ID       uint32
	Currency string
	Scale    uint8
	Units    int32
}

var registry = map[string]Ledger{
	"north/gbp":  {71, "GBP", 2, 100},
	"south/gbp":  {72, "GBP", 2, 100},
	"north/gbp7": {101, "GBP", 7, 10000000},
	"north/eur7": {102, "EUR", 7, 10000000},
	"north/usd7": {103, "USD", 7, 10000000},
	"south/gbp7": {201, "GBP", 7, 10000000},
	"south/eur7": {202, "EUR", 7, 10000000},
	"south/usd7": {203, "USD", 7, 10000000},
}

// Unknown scopes have no ledger ID and zero spending authority.
// Each supported tenant has a disjoint block of 26^3 IDs above the
// historical assignments. Registration requires an operator directory entry.
func For(scope string) Ledger {
	if l, ok := registry[scope]; ok {
		return l
	}
	tenant, code, ok := strings.Cut(scope, "/")
	if !ok || len(code) != 4 || code[3] != '7' || (tenant != "north" && tenant != "south") {
		return Ledger{}
	}
	var index uint32
	for _, c := range code[:3] {
		if c < 'a' || c > 'z' {
			return Ledger{}
		}
		index = index*26 + uint32(c-'a')
	}
	base := uint32(1000)
	if tenant == "south" {
		base += 26 * 26 * 26
	}
	return Ledger{base + index, strings.ToUpper(code[:3]), 7, 10000000}
}
func Limit(scope string) int32 { return For(scope).Units * 100 }
