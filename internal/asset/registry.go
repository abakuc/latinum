// Package asset binds immutable ledger identities to units. Never reuse an ID.
package asset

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
func For(scope string) Ledger  { return registry[scope] }
func Limit(scope string) int32 { return For(scope).Units * 100 }
