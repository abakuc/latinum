package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// The function handle has mutable call state even when the session was copied.
type checkedDecision struct {
	api.Function
	active  atomic.Int32
	overlap atomic.Bool
}

func (d *checkedDecision) Call(ctx context.Context, args ...uint64) ([]uint64, error) {
	if d.active.Add(1) != 1 {
		d.overlap.Store(true)
	}
	defer d.active.Add(-1)
	if d.Function != nil {
		return d.Function.Call(ctx, args...)
	}
	time.Sleep(20 * time.Millisecond)
	return []uint64{256}, nil
}

type retryLedger struct {
	tb.Client
	expected tb.Transfer
	calls    atomic.Int32
}

func (l *retryLedger) CreateTransfers(tr []tb.Transfer) ([]tb.CreateTransferResult, error) {
	require(len(tr) == 1 && tr[0] == l.expected, "altered retry reached ledger")
	l.calls.Add(1)
	return []tb.CreateTransferResult{{Status: tb.TransferExists}}, nil
}

func TestRetryDecision(t *testing.T) {
	ctx := context.Background()
	decision := &checkedDecision{}
	var flow session
	flow.ctx = ctx
	flow.decide = &decisionHandle{fn: decision}
	if path := os.Getenv("LATINUM_WASM"); path != "" {
		rt := wazero.NewRuntime(ctx)
		defer rt.Close(ctx)
		mod := must(rt.Instantiate(ctx, must(os.ReadFile(path))))
		decision.Function = mod.ExportedFunction("decide")
		require(decision.Function != nil, "missing decision module")
		flow.advance(0, 0, 1)
		flow.advance(0, 1, 1)
	}
	proposal := sealedProposal(100)
	var requests atomic.Int32
	barrier := make(chan struct{})
	old := httpLocal
	defer func() { httpLocal = old }()
	httpLocal = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var pair []string
		check(json.NewDecoder(r.Body).Decode(&pair))
		answer := proposal
		switch pair[0] {
		case "reserve":
			if requests.Add(1) == 3 {
				close(barrier)
			}
			select {
			case <-barrier:
			case <-time.After(3 * time.Second):
				panic("retries did not overlap")
			}
			answer = "duplicate"
			if pair[1] != intent {
				answer = "conflict"
			}
		case "proposal", "audit-proposal":
		case "decision", "audit-decision", "charge", "dispatch":
			answer += "|checker|release"
		default:
			panic("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer))}, nil
	})}
	id := tb.ToUint128
	ledger := &retryLedger{expected: tb.Transfer{ID: id(102), Ledger: 1, Code: 1, DebitAccountID: id(2), CreditAccountID: id(3), Amount: id(2500)}}
	raceRetries(flow, ledger, ledger.expected)
	if decision.overlap.Load() {
		t.Fatal("overlapping calls to one decision handle")
	}
	if ledger.calls.Load() != 2 || requests.Load() != 3 {
		t.Fatal("lost retry or conflict")
	}
}
