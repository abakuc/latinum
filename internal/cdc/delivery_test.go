package cdc

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abakuc/latinum/internal/batch"
	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const validBody = `{"type":"two_phase_pending","timestamp":"91","ledger":202,"transfer":{"id":1,"amount":1000,"timestamp":"91","code":3},"debit_account":{"id":2},"credit_account":{"id":3}}`

// fakeStore follows local/store.ts: conditional first row, side rows in the
// same write, "duplicate" or "conflict" against an existing receipt.
type fakeStore struct {
	mu   sync.Mutex
	rows map[string]string
}

func (f *fakeStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req []string
	if json.NewDecoder(r.Body).Decode(&req) != nil || len(req) < 2 {
		w.WriteHeader(500)
		return
	}
	key, value := req[0], req[1]
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/lookup" {
		fmt.Fprint(w, f.rows[key])
		return
	}
	if previous, ok := f.rows[key]; ok {
		if previous == value {
			fmt.Fprint(w, "duplicate")
		} else {
			fmt.Fprint(w, "conflict")
		}
		return
	}
	rows := []string{key, "audit-" + key}
	if strings.HasPrefix(key, "projection-") {
		rows = append(rows, "inbox-"+key)
	}
	for _, k := range rows {
		f.rows[k] = value
	}
	fmt.Fprint(w, "created")
}

func (f *fakeStore) get(key string) string { f.mu.Lock(); defer f.mu.Unlock(); return f.rows[key] }

type fakeLedger struct {
	fail int
	rows map[string]tb.Transfer
}

func (f *fakeLedger) LookupTransfers(ids []tb.Uint128) ([]tb.Transfer, error) {
	if f.fail > 0 {
		f.fail--
		return nil, errors.New("replica unavailable")
	}
	if x, ok := f.rows[ids[0].BigInt().String()]; ok {
		return []tb.Transfer{x}, nil
	}
	return nil, nil
}

// fakeBroker dead-letters on reject, as the declared route does, unless
// broken is set.
type fakeBroker struct {
	mu      sync.Mutex
	pending [][]byte
	dead    [][]byte
	acked   [][]byte
	broken  bool
}

type ack struct {
	b    *fakeBroker
	body []byte
}

func (a ack) Ack(uint64, bool) error {
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	a.b.acked = append(a.b.acked, a.body)
	return nil
}
func (a ack) Nack(uint64, bool, bool) error { return errors.New("unexpected nack") }
func (a ack) Reject(_ uint64, requeue bool) error {
	if requeue {
		return errors.New("unexpected requeue")
	}
	a.b.mu.Lock()
	defer a.b.mu.Unlock()
	if !a.b.broken {
		a.b.dead = append(a.b.dead, a.body)
	}
	return nil
}

func (b *fakeBroker) delivery(body []byte) amqp.Delivery {
	return amqp.Delivery{Acknowledger: ack{b, body}, Body: body}
}

func (b *fakeBroker) Get(name string, _ bool) (amqp.Delivery, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if name != queue || len(b.pending) == 0 {
		return amqp.Delivery{}, false, nil
	}
	body := b.pending[0]
	b.pending = b.pending[1:]
	return amqp.Delivery{Acknowledger: ack{b, body}, Body: body}, true, nil
}

func (b *fakeBroker) QueueDeclarePassive(name string, _, _, _, _ bool, _ amqp.Table) (amqp.Queue, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if name != deadLetters {
		return amqp.Queue{}, errors.New("unexpected queue")
	}
	return amqp.Queue{Name: name, Messages: len(b.dead)}, nil
}

func (b *fakeBroker) counts() (pending, dead, acked int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pending), len(b.dead), len(b.acked)
}

func testStream(t *testing.T, ledger *fakeLedger) (*Stream, *fakeStore, *fakeBroker, *httptest.Server) {
	t.Helper()
	store := &fakeStore{rows: map[string]string{}}
	server := httptest.NewServer(store)
	t.Cleanup(server.Close)
	broker := &fakeBroker{}
	s := newStream("aws", ledger, map[uint32]string{202: "north"}, func() {})
	s.store = server.URL + "/"
	s.broker = broker
	s.retry = retryPolicy{attempts: 3, delay: time.Millisecond}
	return s, store, broker, server
}

func pendingTransfer() *fakeLedger {
	x := tb.Transfer{ID: tb.ToUint128(1), Amount: tb.ToUint128(1000), Timestamp: 91, Ledger: 202, Code: 3, Flags: tb.TransferFlags{Pending: true}.ToUint16(), DebitAccountID: tb.ToUint128(2), CreditAccountID: tb.ToUint128(3)}
	return &fakeLedger{rows: map[string]tb.Transfer{"1": x}}
}

func quarantineKey(reason string, body []byte) string {
	return fmt.Sprintf("quarantine-%s-%x", reason, sha256.Sum256(body))
}

func TestRefusedDeliveriesAreQuarantinedAndConsumptionContinues(t *testing.T) {
	s, store, broker, _ := testStream(t, pendingTransfer())
	oversize := []byte(`{"pad":"` + strings.Repeat("a", quarantineBytes) + `"}`)
	cases := []struct {
		body   string
		reason string
	}{
		{"not json", "malformed"},
		{`{"type":"x","Type":"y"}`, "malformed"},
		{strings.Replace(validBody, `"ledger":202`, `"ledger":999`, 1), "ledger"},
		{strings.Replace(validBody, `"id":1,`, `"id":0,`, 1), "identity"},
		{strings.Replace(validBody, `"amount":1000`, `"amount":1001`, 1), "mismatch"},
		{strings.Replace(validBody, `"id":1,`, `"id":5,`, 1), "mismatch"},
		{validBody, ""},
		{validBody, ""},
		// Same receipt key, different bytes: the first receipt must win.
		{strings.Replace(validBody, `{"type"`, `{ "type"`, 1), "conflict"},
		{string(oversize), "malformed"},
	}
	ctx := t.Context()
	for i, c := range cases {
		if err := s.deliver(ctx, broker.delivery([]byte(c.body))); err != nil {
			t.Fatalf("case %d stopped the consumer: %v", i, err)
		}
		if c.reason == "" {
			continue
		}
		key := quarantineKey(c.reason, []byte(c.body))
		want := c.reason + ":" + base64.StdEncoding.EncodeToString([]byte(c.body))
		if len(c.body) > quarantineBytes {
			want = fmt.Sprintf("%s:oversize:%d", c.reason, len(c.body))
		}
		if store.get(key) != want || store.get("audit-"+key) != want {
			t.Fatalf("case %d quarantine %q", i, store.get(key))
		}
	}
	_, dead, acked := broker.counts()
	if dead != 8 || acked != 2 {
		t.Fatalf("dead=%d acked=%d", dead, acked)
	}
	key := "projection-7001-202-two_phase_pending-91-1"
	if store.get(key) != validBody || store.get("inbox-"+key) != validBody {
		t.Fatal("original receipt replaced")
	}
	if s.Receipt("1") == "" {
		t.Fatal("valid delivery not observed")
	}
}

// A seal is confirmed with the engine like any event, and leaves no receipt.
// Nothing else on its ledger is accepted.
func TestSealsAreNotPayments(t *testing.T) {
	body := func(code, amount int) string {
		return fmt.Sprintf(`{"type":"single_phase","timestamp":"91","ledger":1,"transfer":{"id":1,"amount":%d,"timestamp":"91","code":%d},"debit_account":{"id":2},"credit_account":{"id":3}}`, amount, code)
	}
	for _, c := range []struct {
		code, amount int
		reason       string
	}{{batch.SealCode, 1, ""}, {batch.SealCode, 2, "mismatch"}, {7, 1, "ledger"}} {
		ledger := &fakeLedger{rows: map[string]tb.Transfer{"1": {ID: tb.ToUint128(1), Amount: tb.ToUint128(1), Timestamp: 91, Ledger: batch.SealLedger, Code: uint16(c.code), DebitAccountID: tb.ToUint128(2), CreditAccountID: tb.ToUint128(3)}}}
		s, store, broker, _ := testStream(t, ledger)
		text := body(c.code, c.amount)
		if err := s.deliver(t.Context(), broker.delivery([]byte(text))); err != nil {
			t.Fatal(err)
		}
		_, dead, acked := broker.counts()
		if c.reason == "" && (acked != 1 || dead != 0 || len(store.rows) != 0 || s.Receipt("1") != "") {
			t.Fatal("a seal was treated as a payment", acked, dead, store.rows)
		}
		if c.reason != "" && (dead != 1 || store.get(quarantineKey(c.reason, []byte(text))) == "") {
			t.Fatal(c, dead, store.rows)
		}
	}
}

func TestTransientFailuresRetryThenDeadLetter(t *testing.T) {
	ledger := pendingTransfer()
	ledger.fail = 2
	s, _, broker, server := testStream(t, ledger)
	if err := s.deliver(t.Context(), broker.delivery([]byte(validBody))); err != nil {
		t.Fatal(err)
	}
	if _, dead, acked := broker.counts(); dead != 0 || acked != 1 {
		t.Fatalf("recovered lookup dead=%d acked=%d", dead, acked)
	}
	// With the store gone, no receipt or quarantine record can be written.
	// The delivery is dead-lettered once the retries are spent.
	server.Close()
	body := []byte(strings.Replace(validBody, `"timestamp":"91"`, `"timestamp":"92"`, 1))
	if err := s.deliver(t.Context(), broker.delivery(body)); err != nil {
		t.Fatal(err)
	}
	if _, dead, acked := broker.counts(); dead != 1 || acked != 1 {
		t.Fatalf("unavailable dead=%d acked=%d", dead, acked)
	}
}

func TestCancellationDuringBackoffRetainsTheDelivery(t *testing.T) {
	ledger := pendingTransfer()
	ledger.fail = 10
	s, _, broker, _ := testStream(t, ledger)
	s.retry = retryPolicy{attempts: 5, delay: time.Hour}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	if err := s.deliver(ctx, broker.delivery([]byte(validBody))); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, dead, acked := broker.counts(); dead != 0 || acked != 0 {
		t.Fatalf("dead=%d acked=%d", dead, acked)
	}
}

func TestMissingDeadLetterCopyStopsTheConsumer(t *testing.T) {
	s, _, broker, _ := testStream(t, pendingTransfer())
	broker.broken = true
	err := s.deliver(t.Context(), broker.delivery([]byte("not json")))
	if !errors.Is(err, errRoute) {
		t.Fatal(err)
	}
}

func TestPoisonEventDoesNotEndConsume(t *testing.T) {
	s, _, broker, _ := testStream(t, pendingTransfer())
	broker.pending = [][]byte{[]byte("not json"), []byte(validBody)}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.consume(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		pending, dead, acked := broker.counts()
		if pending == 0 && dead == 1 && acked == 1 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("consume ended: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending=%d dead=%d acked=%d", pending, dead, acked)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
