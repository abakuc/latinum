package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/internal/asset"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

var mismatch = errors.New("ledger discrepancy")
var id = tb.ToUint128

type worker struct {
	db        *sql.DB
	client    tb.Client
	engine    *approval.Engine
	afterSend func(tb.Transfer) error
}
type record struct {
	Operation   string `json:"operation"`
	Payee       string `json:"payee"`
	Amount      string `json:"amount"`
	Reservation string `json:"reservation"`
	Settlement  string `json:"settlement"`
	Timestamp   string `json:"timestamp"`
}
type snapshot struct {
	Currency  string   `json:"currency"`
	Scale     uint8    `json:"scale"`
	Funding   string   `json:"funding"`
	FundingID string   `json:"fundingId"`
	Scope     string   `json:"scope"`
	Revision  int64    `json:"revision"`
	AsOf      int64    `json:"asOf"`
	Available string   `json:"available"`
	Received  string   `json:"received"`
	History   []record `json:"history"`
	Evidence  string   `json:"evidence"`
}

// This persistent ID namespace is independent of HTTP routes. Changing it would break recovery.
func key(scope, operation, leg string) tb.Uint128 {
	h := sha256.Sum256([]byte("latinum/v1/" + scope + "/" + operation + "/" + leg))
	return tb.BytesToUint128([16]byte(h[:16]))
}
func ledger(scope string) uint32 {
	return asset.For(scope).ID
}
func accounts(l uint32) []tb.Account {
	var a []tb.Account
	for i := uint64(1); i <= 3; i++ {
		a = append(a, tb.Account{ID: id(uint64(l)*10 + i), Ledger: l, Code: 1, Flags: tb.AccountFlags{DebitsMustNotExceedCredits: i == 2}.ToUint16()})
	}
	return a
}
func fields(scope string, x approval.Item) (tb.Transfer, tb.Transfer) {
	l := ledger(scope)
	a := accounts(l)
	hold := tb.Transfer{ID: key(scope, x.ID, "hold"), DebitAccountID: a[1].ID, CreditAccountID: a[2].ID, Amount: id(uint64(x.Amount)), UserData128: key(scope, x.Seal, "seal"), Ledger: l, Code: 2, Flags: tb.TransferFlags{Pending: true}.ToUint16()}
	post := hold
	post.ID = key(scope, x.ID, "post")
	post.PendingID = hold.ID
	post.Flags = tb.TransferFlags{PostPendingTransfer: true}.ToUint16()
	return hold, post
}

// Record uncertainty before network I/O. A positive create response alone
// never closes an operation. Only an exact lookup can do that.
func (w *worker) ensure(t tb.Transfer) (tb.Transfer, error) {
	token := t.ID.BigInt().String()
	hasher := sha256.New()
	for _, v := range []tb.Uint128{t.ID, t.DebitAccountID, t.CreditAccountID, t.Amount, t.PendingID, t.UserData128} {
		raw := v.Bytes()
		hasher.Write(raw[:])
	}
	for _, v := range []uint64{t.UserData64, uint64(t.UserData32), uint64(t.Timeout), uint64(t.Ledger), uint64(t.Code), uint64(t.Flags)} {
		hasher.Write(binary.LittleEndian.AppendUint64(nil, v))
	}
	payload := fmt.Sprintf("%x", hasher.Sum(nil))
	_, err := w.db.Exec("INSERT OR IGNORE INTO sends(id,payload,phase) VALUES(?,?,'unknown')", token, payload)
	if err != nil {
		return t, err
	}
	var phase string
	err = w.db.QueryRow("SELECT phase FROM sends WHERE id=? AND payload=?", token, payload).Scan(&phase)
	if err != nil {
		return t, err
	}
	rows, err := w.client.LookupTransfers([]tb.Uint128{t.ID})
	if err != nil {
		return t, err
	}
	if len(rows) == 0 {
		if phase != "unknown" {
			return t, mismatch
		}
		if _, err = w.client.CreateTransfers([]tb.Transfer{t}); err != nil {
			return t, err
		}
		if w.afterSend != nil {
			if err = w.afterSend(t); err != nil {
				return t, err
			}
		}
		rows, err = w.client.LookupTransfers([]tb.Uint128{t.ID})
		if err != nil {
			return t, err
		}
	}
	if len(rows) != 1 || rows[0].Timestamp == 0 {
		return t, mismatch
	}
	t.Timestamp = rows[0].Timestamp
	if t != rows[0] {
		return t, mismatch
	}
	if phase == "unknown" {
		_, err = w.db.Exec("UPDATE sends SET phase='confirmed' WHERE id=? AND payload=?", token, payload)
	}
	return t, err
}

func (w *worker) reconcile(ctx context.Context, s approval.State) (snapshot, error) {
	result := snapshot{Scope: s.Scope, Revision: s.Revision, History: []record{}}
	released, err := w.engine.Released(ctx, s)
	if err != nil {
		return result, err
	}
	l := ledger(s.Scope)
	a := accounts(l)
	unit := asset.For(s.Scope)
	result.Currency, result.Scale = unit.Currency, unit.Scale
	funding := uint64(unit.Units) * 10000
	// Preserve the historical transfer key across sender restarts.
	seed := tb.Transfer{ID: key(s.Scope, "opening", "seed"), DebitAccountID: a[0].ID, CreditAccountID: a[1].ID, Amount: id(funding), Ledger: l, Code: 1}
	if _, err = w.ensure(seed); err != nil {
		return result, err
	}
	var total uint64
	for _, x := range released {
		if err = ctx.Err(); err != nil {
			return result, err
		}
		hold, post := fields(s.Scope, x)
		if _, err = w.ensure(hold); err != nil {
			return result, err
		}
		settled, err := w.ensure(post)
		if err != nil {
			return result, err
		}
		total += uint64(x.Amount)
		result.History = append(result.History, record{x.ID, x.Payee, strconv.Itoa(int(x.Amount)), hold.ID.BigInt().String(), post.ID.BigInt().String(), strconv.FormatUint(settled.Timestamp, 10)})
	}
	if total > funding {
		return result, mismatch
	}
	got, err := w.client.LookupAccounts([]tb.Uint128{a[0].ID, a[1].ID, a[2].ID})
	if err != nil {
		return result, err
	}
	a[0].DebitsPosted = id(funding)
	a[1].CreditsPosted = id(funding)
	a[1].DebitsPosted = id(total)
	a[2].CreditsPosted = id(total)
	if len(got) != len(a) {
		return result, mismatch
	}
	for i, row := range got {
		a[i].Timestamp = row.Timestamp
		if row.Timestamp == 0 || a[i] != row {
			return result, mismatch
		}
	}
	result.FundingID = seed.ID.BigInt().String()
	result.Funding = got[0].DebitsPosted.BigInt().String()
	credits := got[1].CreditsPosted.BigInt()
	result.Available = credits.Sub(credits, got[1].DebitsPosted.BigInt()).String()
	result.Received = got[2].CreditsPosted.BigInt().String()
	result.Evidence = result.digest()
	result.AsOf = time.Now().UnixMilli()
	return result, nil
}

func (w *worker) sync(ctx context.Context, scope string) error {
	var body string
	var version int64
	err := w.db.QueryRow("SELECT version,body FROM events WHERE scope=? ORDER BY version DESC LIMIT 1", scope).Scan(&version, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var s approval.State
	if json.Unmarshal([]byte(body), &s) != nil || s.Scope != scope || s.Revision != version {
		return mismatch
	}
	result, err := w.reconcile(ctx, s)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = w.db.Exec("INSERT OR REPLACE INTO snapshots(scope,version,body) VALUES(?,?,?)", scope, version, string(encoded))
	return err
}

// Exclude the poll time so that a restart can reproduce the comparison.
func (s snapshot) digest() string {
	s.AsOf = 0
	s.Evidence = ""
	data, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
