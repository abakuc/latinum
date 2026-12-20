package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/abakuc/latinum/internal/book"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// Each record is write-once. Only the intent has secondary uniqueness keys.
// After a lost response the caller re-reads every key before proceeding.
type registry interface {
	read(context.Context, string) (string, error)
	insert(context.Context, string, string, string, string) error
}
type accountStore interface {
	LookupAccounts([]tb.Uint128) ([]tb.Account, error)
	CreateAccounts([]tb.Account) ([]tb.CreateAccountResult, error)
}
type registration struct {
	Request  string        `json:"requestId"`
	Scope    string        `json:"scope"`
	Currency string        `json:"currency"`
	Scale    uint8         `json:"scale"`
	Ledger   uint32        `json:"ledger"`
	Account  *book.Account `json:"account,omitempty"`
}
type registrar struct {
	store    registry
	accounts accountStore
	check    func(context.Context, uint64, uint64, uint64) bool
	current  func() bool
}

func regKey(kind string, parts ...string) string {
	b, _ := json.Marshal(parts)
	return fmt.Sprintf("reg-%s-%x", kind, sha256.Sum256(b))
}
func (r registration) identity() string {
	if r.Account == nil {
		return regKey("id", "ledger", decimal(uint64(r.Ledger)))
	}
	return regKey("id", "account", r.Account.ID)
}
func (r registration) confirmed() string { return regKey("done", r.identity()) }

func (s registrar) register(ctx context.Context, tenant string, r registration, rows []tb.Account) int {
	if !strings.HasPrefix(r.Scope, tenant+"/") {
		return 403
	}
	if !s.current() {
		return 403
	}
	op := "ledger"
	if r.Account != nil {
		op = "account"
		parent := r
		parent.Account = nil
		value, err := s.store.read(ctx, parent.confirmed())
		if err != nil {
			return 503
		}
		var stored registration
		if value == "" {
			return 409
		}
		if json.Unmarshal([]byte(value), &stored) != nil || stored.Request == "" {
			return 503
		}
		parent.Request = stored.Request
		if parent != stored {
			return 503
		}
		if missing, err := s.inspect(accounts(parent.Ledger)); err != nil || len(missing) != 0 {
			return 503
		}
	}
	intent := regKey("intent", tenant, op, r.Request)
	pending := regKey("pending", intent)
	raw, _ := json.Marshal(r)
	value := string(raw)
	key := r.identity()
	previous, err := s.store.read(ctx, intent)
	if err != nil {
		return 503
	}
	if previous == "" {
		if !s.current() {
			return 403
		}
		if !s.check(ctx, 0, 0, 9) {
			return 503
		}
		for i := 0; i < 61; i++ {
			slot := ""
			if r.Account != nil {
				slot = regKey("slot", r.Scope, strconv.Itoa(i))
				occupied, err := s.store.read(ctx, slot)
				if err != nil {
					return 503
				}
				if occupied != "" {
					continue
				}
			}
			if !s.current() {
				return 403
			}
			// The write result can be lost. Only a durable match admits Create.
			_ = s.store.insert(ctx, intent, value, key, slot)
			previous, err = s.store.read(ctx, intent)
			if err != nil {
				return 503
			}
			if previous != "" {
				break
			}
			owner, err := s.store.read(ctx, key)
			if err != nil {
				return 503
			}
			if owner != "" {
				if owner == value {
					return 503
				}
				return 409
			}
			if slot == "" {
				return 503
			}
			occupied, err := s.store.read(ctx, slot)
			if err != nil || occupied == "" {
				return 503
			}
		}
		if previous == "" {
			return 409
		}
	}
	if previous != value {
		return 409
	}
	if owner, err := s.store.read(ctx, key); err != nil || owner != value {
		return 503
	}
	stage, err := s.store.read(ctx, pending)
	if err != nil {
		return 503
	}
	done, err := s.store.read(ctx, r.confirmed())
	if err != nil {
		return 503
	}
	if !s.current() {
		return 403
	}
	if done != "" {
		if stage == "" {
			stage, err = s.store.read(ctx, pending)
			if err != nil {
				return 503
			}
		}
		if stage != value || done != value {
			return 503
		}
		if missing, err := s.inspect(rows); err != nil || len(missing) != 0 {
			return 503
		}
		return 200
	}
	if stage == "" {
		if !s.check(ctx, 9, 1, 19) {
			return 503
		}
		if s.store.insert(ctx, pending, value, "", "") != nil {
			return 503
		}
		if stage, err = s.store.read(ctx, pending); err != nil || stage != value {
			return 503
		}
	} else if stage != value || !s.check(ctx, 19, 2, 19) {
		return 503
	}
	if !s.current() {
		return 403
	}
	missing, err := s.inspect(rows)
	if err != nil {
		return 503
	}
	if len(missing) > 0 {
		if !s.current() {
			return 403
		}
		if _, err = s.accounts.CreateAccounts(missing); err != nil {
			return 503
		}
		if missing, err = s.inspect(rows); err != nil || len(missing) != 0 {
			return 503
		}
	}
	if !s.current() {
		return 403
	}
	if !s.check(ctx, 19, 3, 31) {
		return 503
	}
	if s.store.insert(ctx, r.confirmed(), value, "", "") != nil {
		return 503
	}
	if done, err = s.store.read(ctx, r.confirmed()); err != nil || done != value {
		return 503
	}
	if !s.current() {
		return 403
	}
	return 200
}

// Compare immutable fields and creation evidence, ignoring mutable counters.
func (s registrar) inspect(rows []tb.Account) ([]tb.Account, error) {
	ids := make([]tb.Uint128, len(rows))
	expected := map[tb.Uint128]tb.Account{}
	for i, row := range rows {
		ids[i] = row.ID
		expected[row.ID] = row
	}
	got, err := s.accounts.LookupAccounts(ids)
	if err != nil {
		return nil, err
	}
	for _, row := range got {
		want, ok := expected[row.ID]
		if !ok || row.Timestamp == 0 {
			return nil, mismatch
		}
		want.Timestamp = row.Timestamp
		want.DebitsPosted, want.CreditsPosted = row.DebitsPosted, row.CreditsPosted
		want.DebitsPending, want.CreditsPending = row.DebitsPending, row.CreditsPending
		if row != want {
			return nil, mismatch
		}
		delete(expected, row.ID)
	}
	var missing []tb.Account
	for _, row := range rows {
		if _, ok := expected[row.ID]; ok {
			missing = append(missing, row)
		}
	}
	return missing, nil
}
