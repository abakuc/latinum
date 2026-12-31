package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// A tenant has one bounded prefix of immutable intents. A new slot cannot
// follow an unfinished intent. The provider claims all three keys atomically.
const capacity = 1024

var unknown = errors.New("unknown")
var conflict = errors.New("conflict")
var mismatch = errors.New("mismatch")
var refused = errors.New("refused")

type entry struct {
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
}
type store interface {
	call(context.Context, string, ...string) (string, error)
}
type profile struct{}

var client = &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (profile) call(ctx context.Context, path string, args ...string) (string, error) {
	data, _ := json.Marshal(args)
	req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:8888/"+path, bytes.NewReader(data))
	if err != nil {
		return "", unknown
	}
	res, err := client.Do(req)
	if err != nil {
		return "", unknown
	}
	defer res.Body.Close()
	data, err = io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || res.StatusCode != 200 || len(data) > 4096 {
		return "", unknown
	}
	return string(data), nil
}
func key(kind string, args ...any) string {
	b, _ := json.Marshal(args)
	return fmt.Sprintf("reg-%s-%x", kind, sha256.Sum256(append([]byte("ledger/"), b...)))
}
func engineID(tenant string, ledger uint32, kind, name string) tb.Uint128 {
	b, _ := json.Marshal([]any{"ledger", tenant, ledger, kind, name})
	sum := sha256.Sum256(b)
	sum[15] |= 128
	return tb.BytesToUint128([16]byte(sum[:16]))
}
func (e entry) keys(tenant string, n int) (string, string, string) {
	identity := key("id", e.Ledger, e.Kind, e.Request)
	switch e.Kind {
	case "ledger":
		identity = key("id", e.Ledger)
	case "account":
		identity = key("id", e.Ledger, e.Account)
	}
	return key("intent", tenant, e.Request), identity, key("slot", tenant, n)
}
func (e entry) text() string { b, _ := json.Marshal(e); return string(b) }

type journal struct {
	tenant string
	db     store
}

func (j journal) read(ctx context.Context, k string) (string, error) {
	return j.db.call(ctx, "lookup", k, "")
}
func (j journal) commit(ctx context.Context, args ...string) error {
	result, err := j.db.call(ctx, "commit", args...)
	if err != nil {
		return unknown
	}
	switch result {
	case "created", "duplicate":
		return nil
	case "conflict":
		return conflict
	}
	return unknown
}

type record struct {
	entry
	stamp, second uint64
	// protected is set only for an account whose engine record has the flag that
	// keeps it out of minus. codes is set only for a definite refusal, which has
	// no stamps and no financial effect.
	protected bool
	codes     string
}

const protectedMark = ",protected"
const refusedMark = "refused:"

func (j journal) load(ctx context.Context) ([]record, error) {
	rows := []record{}
	for n := 0; n <= capacity; n++ {
		raw, err := j.read(ctx, key("slot", j.tenant, n))
		if err != nil {
			return nil, unknown
		}
		if raw == "" {
			return rows, nil
		}
		var e entry
		if n == capacity || json.Unmarshal([]byte(raw), &e) != nil || raw != e.text() || !valid(rows, e) {
			return nil, unknown
		}
		intent, identity, _ := e.keys(j.tenant, n)
		for _, k := range []string{intent, identity} {
			if v, err := j.read(ctx, k); err != nil || v != raw {
				return nil, unknown
			}
		}
		done, err := j.read(ctx, key("done", intent, raw))
		if err != nil {
			return nil, unknown
		}
		if done == "" {
			return append(rows, record{entry: e}), unknown
		}
		if codes, ok := strings.CutPrefix(done, refusedMark); ok {
			if e.Kind == "ledger" || e.Kind == "account" || !recordable(codes, e.Kind == "linked") {
				return nil, unknown
			}
			rows = append(rows, record{entry: e, codes: codes})
			continue
		}
		protected := false
		if e.Kind == "account" {
			done, protected = strings.CutSuffix(done, protectedMark)
		}
		var second uint64
		if e.Kind == "linked" {
			var rest string
			done, rest, _ = strings.Cut(done, ",")
			second, err = strconv.ParseUint(rest, 10, 64)
			if err != nil || strconv.FormatUint(second, 10) != rest {
				return nil, unknown
			}
		}
		stamp, err := strconv.ParseUint(done, 10, 64)
		if err != nil || stamp == 0 || e.Kind == "linked" && second <= stamp || strconv.FormatUint(stamp, 10) != done {
			return nil, unknown
		}
		rows = append(rows, record{entry: e, stamp: stamp, second: second, protected: protected})
	}
	return nil, unknown
}
