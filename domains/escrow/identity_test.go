package escrow

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/abakuc/latinum/internal/asset"
	"github.com/abakuc/latinum/internal/book"
)

// These are namespace reservations. Deriving an ID confers no authority to use it.
func TestLedgerAndAccountNamespaces(t *testing.T) {
	pinned := map[string]uint32{
		"north/gbp": 71, "south/gbp": 72,
		"north/gbp7": 101, "north/eur7": 102, "north/usd7": 103,
		"south/gbp7": 201, "south/eur7": 202, "south/usd7": 203,
	}
	ledgers := make(map[uint32]string)
	accounts := make(map[string]string)
	check := func(scope, currency string, scale uint8, units int32, id uint32) {
		l := asset.For(scope)
		if l.ID != id || l.Currency != currency || l.Scale != scale || l.Units != units {
			t.Fatalf("%s changed mapping: %+v", scope, l)
		}
		if other, ok := ledgers[l.ID]; ok {
			t.Fatalf("ledger %s aliases %s", scope, other)
		}
		ledgers[l.ID] = scope
		rows, err := Accounts(scope, book.Chart{"revenue:fees": "revenue"})
		if err != nil || len(rows) != 4 {
			t.Fatalf("%s: %v %v", scope, rows, err)
		}
		for _, row := range rows {
			if other, ok := accounts[row.ID]; ok || row.ID == "" || row.ID == "0" {
				t.Fatalf("invalid or shared ID %q for %s/%s and %s", row.ID, scope, row.Address, other)
			}
			accounts[row.ID] = scope + "/" + row.Address
		}
	}
	for i, tenant := range []string{"north", "south"} {
		check(tenant+"/gbp", "GBP", 2, 100, pinned[tenant+"/gbp"])
		next := uint32(1000 + i*26*26*26)
		for a := 'a'; a <= 'z'; a++ {
			for b := 'a'; b <= 'z'; b++ {
				for c := 'a'; c <= 'z'; c++ {
					code := fmt.Sprintf("%c%c%c", a, b, c)
					scope := tenant + "/" + code + "7"
					id, ok := pinned[scope]
					if !ok {
						id = next
					}
					check(scope, strings.ToUpper(code), 7, 10_000_000, id)
					next++
				}
			}
		}
	}
	if len(ledgers) != 35154 || len(accounts) != 140616 {
		t.Fatal(len(ledgers), len(accounts))
	}
	for _, scope := range []string{"", "north/", "other/gbp7", "north/GBP7", "north/eur", "south/usd8", "north/gbp7/x"} {
		if _, err := Accounts(scope, nil); err == nil || asset.For(scope).ID != 0 || asset.Limit(scope) != 0 {
			t.Fatalf("unexpected mapping %q", scope)
		}
	}
}

func TestChartExtensionPreservesIdentityAndPreview(t *testing.T) {
	const scope = "north/eur7"
	chart := book.Chart{"revenue:fees": "revenue"}
	req := book.Request{Template: "payment", Reference: "charge", Postings: []book.Posting{{Debit: "escrow", Credit: "revenue:fees", Amount: "1"}}}
	p, err := Resolve(scope, chart, req, nil)
	if err != nil || p.Amount != "1" || p.Scale != 7 || p.Revision != 1 {
		t.Fatal(p, err)
	}
	chart["asset:bank"] = "asset"
	chart["expense:fee"] = "expense"
	chart["equity:capital"] = "equity"
	chart["liability:client"] = "liability"
	rows, err := Accounts(scope, chart)
	if err != nil || len(rows) != 8 {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		want := "credit"
		if row.Kind == "asset" || row.Kind == "expense" {
			want = "debit"
		}
		if row.Normal != want {
			t.Fatal(row)
		}
	}
	q, err := Resolve(scope, chart, req, nil)
	if err != nil || !slices.Equal(p.Accounts, q.Accounts) || book.Hash(p) != book.Hash(q) {
		t.Fatalf("unrelated chart extension changed preview: %v %v", q, err)
	}
	for _, v := range []string{"0.0000001", "01", "1e0", "-1", "0", "1000000001"} {
		req.Postings[0].Amount = v
		if _, err := Resolve(scope, chart, req, nil); err == nil {
			t.Errorf("accepted %q", v)
		}
	}
	for _, invalid := range []book.Chart{{"revenue:fees": "other"}, {"funding": "asset"}, {"revenue::fees": "revenue"}} {
		if _, err := Accounts(scope, invalid); err == nil {
			t.Errorf("accepted %v", invalid)
		}
	}
}
