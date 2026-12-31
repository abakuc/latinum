// Package energy maps the single synthetic EV-01 plan into two isolated books.
package energy

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
)

// The comparison permits one pinned vector only. A changed tariff, evidence
// digest, endpoint or unit requires a new comparison, never a replacement send.
//
//go:embed ev01.json
var pinned string

type Book struct {
	Ledger  int
	Asset   string
	Entries []map[string]any
}

func Plan(trace []byte) ([]Book, error) {
	if !bytes.Equal(bytes.TrimSpace(trace), bytes.TrimSpace([]byte(pinned))) {
		return nil, errors.New("unrecognised EV-01 plan")
	}
	var plan struct {
		Postings []struct{ Purpose, Asset, Debit, Credit, Amount string }
	}
	if err := json.Unmarshal(trace, &plan); err != nil {
		return nil, err
	}
	var books []Book
	for i, p := range plan.Postings {
		id := 81001 + i
		key := fmt.Sprintf("ev01-session-1-%d-%s", id, p.Purpose)
		books = append(books, Book{id, p.Asset, []map[string]any{
			{"kind": "ledger", "ledger": id, "asset": p.Asset, "requestId": key + "-ledger"},
			{"kind": "account", "ledger": id, "account": p.Debit, "normal": "debit", "requestId": key + "-debit"},
			{"kind": "account", "ledger": id, "account": p.Credit, "normal": "credit", "requestId": key + "-credit"},
			{"kind": "transfer", "ledger": id, "debit": p.Debit, "credit": p.Credit, "amount": p.Amount, "requestId": key},
		}})
	}
	return books, nil
}
