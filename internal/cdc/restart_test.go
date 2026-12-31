package cdc

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const progress = "tigerbeetle.internal.progress.7001"

type output struct {
	sync.Mutex
	b bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) { o.Lock(); defer o.Unlock(); return o.b.Write(p) }
func (o *output) String() string              { o.Lock(); defer o.Unlock(); return o.b.String() }

func store(t *testing.T, s *Stream, headers amqp.Table) {
	t.Helper()
	if err := s.ch.PublishWithContext(t.Context(), "", progress, false, false, amqp.Publishing{DeliveryMode: amqp.Persistent, Headers: headers}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); depth(t, s, progress) != 1; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("position not stored")
		}
	}
}

// TestConnectedBridge runs in a provider profile's fixture container with the
// released TigerBeetle, the real broker and the profile's receipt store.
func TestConnectedBridge(t *testing.T) {
	if os.Getenv("LATINUM_CDC_PROFILE") != "1" {
		t.Skip("provider profile only")
	}
	const bin, ledger = "/app/tigerbeetle", 778
	first, addr := replicaAt(t)
	defer first.Close()
	accounts := []tb.Account{{ID: tb.ToUint128(1), Ledger: ledger, Code: 1}, {ID: tb.ToUint128(2), Ledger: ledger, Code: 1}}
	if res, err := first.CreateAccounts(accounts); err != nil || len(res) != 2 || res[0].Status != tb.AccountCreated || res[1].Status != tb.AccountCreated {
		t.Fatal(res, err)
	}
	s := newStream("profile", first, map[uint32]string{ledger: "north"}, func() {})
	if err := s.open(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Later tests use fresh replicas, which must not inherit this position.
	defer func() { _, _ = s.ch.QueueDelete(progress, false, false, false) }()

	begin := func(option string) {
		t.Helper()
		for attempt := 1; ; attempt++ {
			out := &output{}
			cmd, err := newBridge(s.conn, bin, addr, out).start(t.Context())
			if err != nil {
				t.Fatal(option, err)
			}
			if last := cmd.Args[len(cmd.Args)-1]; last != option {
				t.Fatal("position", last, option)
			}
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			for deadline := time.Now().Add(10 * time.Second); !strings.Contains(out.String(), "Starting CDC") && time.Now().Before(deadline); {
				select {
				case <-done:
					deadline = time.Time{}
				case <-time.After(2 * time.Millisecond):
				}
			}
			_ = cmd.Process.Kill()
			<-done
			if strings.Contains(out.String(), "Starting CDC") {
				return
			}
			// The broker may not yet have noticed that the last bridge is gone.
			if attempt == 20 || !strings.Contains(out.String(), "RESOURCE_LOCKED") {
				t.Fatalf("%s: %s", option, out)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	begin("--idle-interval-ms=100") // No queue yet. The bridge declares it.
	begin("--idle-interval-ms=100") // An empty queue.
	base := time.Now().Add(-time.Hour).UnixNano() &^ 255
	for low := range int64(256) {
		store(t, s, amqp.Table{"release": "0.18.2", "timestamp": base | low})
		begin("--timestamp-last=" + strconv.FormatInt(base|low, 10))
		if n := depth(t, s, progress); n != 1 {
			t.Fatal("position lost", low, n)
		}
	}

	// The option bypasses TigerBeetle's checks, so nothing may start here.
	for name, headers := range map[string]amqp.Table{
		"zero": {"release": "0.18.2", "timestamp": int64(0)}, "missing": {"release": "0.18.2"},
		"newer": {"release": "0.99.0", "timestamp": base},
	} {
		store(t, s, headers)
		if cmd, err := newBridge(s.conn, bin, addr, os.Stderr).start(t.Context()); !errors.Is(err, errPosition) || cmd != nil {
			t.Fatal(name, err)
		}
		if n := depth(t, s, progress); n != 1 {
			t.Fatal("refused position lost", name, n)
		}
	}

	// Every start above registered a client, and the engine evicts the oldest
	// when it has too many. Go on with a new one.
	client, err := tb.NewClient(tb.ToUint128(7001), addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	s.client = client

	// Kill the bridge around and during batches. Every transfer still arrives.
	store(t, s, amqp.Table{"release": "0.18.2", "timestamp": base})
	b := newBridge(s.conn, bin, addr, os.Stderr)
	b.restarts = 50 // Killed on purpose. The wait stays at a second, then doubles.
	failure := make(chan error, 2)
	if err := b.run(t.Context(), failure); err != nil {
		t.Fatal(err)
	}
	go func() { failure <- s.consume(t.Context()) }()
	kill := func() {
		// Only the bridge runs `tigerbeetle amqp` in this container's process space.
		if err := exec.Command("/usr/bin/env", "sh", "-c", `for p in /proc/[0-9]*; do if tr '\0' ' ' < "$p/cmdline" 2> /dev/null | grep -q '^/app/tigerbeetle amqp '; then kill -9 "${p#/proc/}"; fi; done; true`).Run(); err != nil {
			t.Error("kill", err)
		}
	}
	next := uint64(9100)
	send := func(n int) []tb.Transfer {
		var ids []tb.Uint128
		for range n {
			next++
			x := tb.Transfer{ID: tb.ToUint128(next), DebitAccountID: tb.ToUint128(1), CreditAccountID: tb.ToUint128(2), Amount: tb.ToUint128(10), Ledger: ledger, Code: 3}
			if res, err := client.CreateTransfers([]tb.Transfer{x}); err != nil || len(res) != 1 || res[0].Status != tb.TransferCreated {
				t.Fatal(res, err)
			}
			ids = append(ids, x.ID)
		}
		rows, err := client.LookupTransfers(ids)
		if err != nil || len(rows) != n {
			t.Fatal(len(rows), err)
		}
		return rows
	}
	arrived := func(rows []tb.Transfer) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for _, x := range rows {
			for s.Verify(x) != nil {
				select {
				case err := <-failure:
					t.Fatal("stopped", err)
				case <-time.After(20 * time.Millisecond):
				}
				if time.Now().After(deadline) {
					t.Fatal("missing event", x.ID)
				}
			}
		}
	}
	arrived(send(20))
	kill()
	down := send(20)
	for _, x := range down {
		if s.Verify(x) == nil {
			t.Fatal("confirmed without its event", x.ID)
		}
	}
	arrived(down)
	rows := send(30)
	kill() // While events are being copied.
	arrived(append(rows, send(30)...))
	kill() // After the last event, so the next start repeats a stored position.
	arrived(send(1))
	for deadline := time.Now().Add(5 * time.Second); depth(t, s, queue) != 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if n := depth(t, s, queue); n != 0 {
		t.Fatal("undelivered events", n)
	}
	if n := depth(t, s, deadLetters); n != 0 {
		t.Fatal("dead letters", n)
	}
	t.Log("256 stored positions started, 3 refused, 101 events kept across 3 kills")
}
