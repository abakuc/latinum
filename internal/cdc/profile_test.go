package cdc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// TestConnectedDeadLetters runs inside a provider profile's fixture container,
// on the broker's network, against the real RabbitMQ, receipt store and a
// fresh TigerBeetle replica. local/profile.sh runs it before any sandbox.
func TestConnectedDeadLetters(t *testing.T) {
	if os.Getenv("LATINUM_CDC_PROFILE") != "1" {
		t.Skip("provider profile only")
	}
	client := replica(t)
	defer client.Close()
	const ledger = 777
	accounts := []tb.Account{{ID: tb.ToUint128(1), Ledger: ledger, Code: 1}, {ID: tb.ToUint128(2), Ledger: ledger, Code: 1}}
	if res, err := client.CreateAccounts(accounts); err != nil || len(res) != 2 || res[0].Status != tb.AccountCreated || res[1].Status != tb.AccountCreated {
		t.Fatal(res, err)
	}
	event := func(id uint64) []byte {
		x := tb.Transfer{ID: tb.ToUint128(id), DebitAccountID: tb.ToUint128(1), CreditAccountID: tb.ToUint128(2), Amount: tb.ToUint128(10), Ledger: ledger, Code: 3}
		if res, err := client.CreateTransfers([]tb.Transfer{x}); err != nil || len(res) != 1 || res[0].Status != tb.TransferCreated {
			t.Fatal(res, err)
		}
		rows, err := client.LookupTransfers([]tb.Uint128{x.ID})
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		return []byte(fmt.Sprintf(`{"type":"single_phase","timestamp":"%[1]d","ledger":%[2]d,"transfer":{"id":%[3]d,"amount":10,"timestamp":"%[1]d","code":3},"debit_account":{"id":1},"credit_account":{"id":2}}`, rows[0].Timestamp, ledger, id))
	}

	ctx := t.Context()
	s := newStream("profile", client, map[uint32]string{ledger: "north"}, func() {})
	s.retry = retryPolicy{attempts: 3, delay: 20 * time.Millisecond}
	if err := s.open(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if dead := depth(t, s, deadLetters); dead != 0 {
		t.Fatalf("probe left %d dead letters", dead)
	}

	valid := event(9001)
	refused := map[string][]byte{
		"malformed": []byte("not json"),
		"ledger":    bytes.Replace(valid, []byte(`"ledger":777`), []byte(`"ledger":999`), 1),
		"mismatch":  bytes.Replace(valid, []byte(`"amount":10`), []byte(`"amount":11`), 1),
		"conflict":  bytes.Replace(valid, []byte(`{"type"`), []byte(`{ "type"`), 1),
	}
	publish(t, s, refused["malformed"], refused["ledger"], refused["mismatch"], valid, valid, refused["conflict"])
	run(t, s, func() bool { return depth(t, s, deadLetters) == len(refused) && s.Receipt("9001") != "" })

	// Each refusal is dead-lettered exactly once with its original bytes and
	// quarantined with its reason. Valid and duplicate deliveries project once.
	seen := map[string]bool{}
	for range refused {
		d, err := s.await(ctx, deadLetters)
		if err != nil || d.Headers["x-death"] == nil {
			t.Fatal("dead letter", err)
		}
		seen[string(d.Body)] = true
		if err = d.Ack(false); err != nil {
			t.Fatal(err)
		}
	}
	for reason, body := range refused {
		if !seen[string(body)] {
			t.Fatal("missing dead letter", reason)
		}
		key := quarantineKey(reason, body)
		if v, err := s.request("lookup", key, ""); err != nil || !strings.HasPrefix(v, reason+":") {
			t.Fatal("quarantine", reason, v, err)
		}
	}
	if depth(t, s, deadLetters) != 0 || s.Receipt("9001") == "" {
		t.Fatal("unexpected dead letters or missing receipt")
	}

	// A store outage defers, then dead-letters as unavailable. The consumer
	// keeps running and projects the next event once the store returns.
	store := s.store
	s.store = "http://127.0.0.1:1/"
	outage := event(9002)
	publish(t, s, outage)
	run(t, s, func() bool { return depth(t, s, deadLetters) == 1 })
	if d, err := s.await(ctx, deadLetters); err != nil || !bytes.Equal(d.Body, outage) || d.Ack(false) != nil {
		t.Fatal("unavailable dead letter", err)
	}
	s.store = store
	publish(t, s, event(9003))
	run(t, s, func() bool { return s.Receipt("9003") != "" })
	if s.Receipt("9003") == "" || s.Receipt("9002") != "" {
		t.Fatal("projection after outage")
	}
	t.Log("dead-letter route, quarantine, retry and continuation verified")
}

func publish(t *testing.T, s *Stream, bodies ...[]byte) {
	t.Helper()
	for _, body := range bodies {
		if err := s.ch.PublishWithContext(t.Context(), exchange, "", false, false, amqp.Publishing{DeliveryMode: amqp.Persistent, Body: body}); err != nil {
			t.Fatal(err)
		}
	}
}

// run consumes until the projection queue is empty and settled reports the
// expected outcome, then stops the loop.
func run(t *testing.T, s *Stream, settled func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.consume(ctx) }()
	deadline := time.Now().Add(30 * time.Second)
	for depth(t, s, queue) != 0 || !settled() {
		select {
		case err := <-done:
			t.Fatal("consume ended", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("queue=%d dead=%d", depth(t, s, queue), depth(t, s, deadLetters))
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func depth(t *testing.T, s *Stream, name string) int {
	t.Helper()
	// The consumer asks about the same queues while it runs. Replies on one
	// channel are matched by order, so this needs a channel of its own.
	ch, err := s.conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	q, err := ch.QueueDeclarePassive(name, true, false, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return q.Messages
}

func replica(t *testing.T) tb.Client { client, _ := replicaAt(t); return client }

func replicaAt(t *testing.T) (tb.Client, string) {
	const bin = "/app/tigerbeetle"
	file := filepath.Join(t.TempDir(), "cdc.tigerbeetle")
	if out, err := exec.Command(bin, "format", "--cluster=7001", "--replica=0", "--replica-count=1", "--development", file).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	cmd := exec.Command(bin, "start", "--addresses=127.0.0.1:0", "--development", file)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	scan := bufio.NewScanner(pipe)
	re := regexp.MustCompile(`cluster=7001: listening on (127\.0\.0\.1:[0-9]+)$`)
	for scan.Scan() {
		if m := re.FindStringSubmatch(scan.Text()); m != nil {
			go func() {
				for scan.Scan() {
				}
			}()
			client, err := tb.NewClient(tb.ToUint128(7001), m[1])
			if err != nil {
				t.Fatal(err)
			}
			return client, m[1]
		}
	}
	t.Fatal("replica unavailable")
	return nil, ""
}
