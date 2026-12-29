package energy

import (
	"strings"
	"testing"
)

func TestAdmission(t *testing.T) {
	books, err := Plan([]byte(pinned))
	if err != nil || len(books) != 2 {
		t.Fatal(err)
	}
	for i, b := range books {
		if b.Ledger != 81001+i || b.Asset != []string{"KWH", "GBP"}[i] || len(b.Entries) != 4 || b.Entries[3]["amount"] != []string{"330000000", "23100000"}[i] {
			t.Fatal(b)
		}
	}
	for _, field := range []string{"KWH", "GBP", `"scale":7`, "330000000", "driver-payable", "session-1", "a5c3aaf4"} {
		changed := strings.Replace(pinned, field, field+"0", 1)
		if _, err = Plan([]byte(changed)); err == nil {
			t.Fatalf("accepted change to %s", field)
		}
	}
}
