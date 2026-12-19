package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const (
	beforeSend   = "before-send"
	afterSend    = "after-send"
	beforeCommit = "before-commit"
	afterCommit  = "after-commit"
)

// Each child blocks at the selected boundary. A normal exit or timeout is
// never accepted as evidence of a crash at that boundary.
type boundary struct {
	Phase  string
	Digest [32]byte
}

func stopAt(phase string, payload []byte) {
	check(json.NewEncoder(os.Stdout).Encode(boundary{phase, sha256.Sum256(payload)}))
	time.Sleep(90 * time.Second)
	panic("fault supervisor did not terminate child")
}

func interrupt(ctx context.Context, phase string) [32]byte {
	limit, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(limit, must(os.Executable()), phase)
	cmd.Stderr = os.Stderr
	pipe := must(cmd.StdoutPipe())
	check(cmd.Start())
	var got boundary
	err := json.NewDecoder(io.LimitReader(pipe, 1024)).Decode(&got)
	killed := cmd.Process.Kill()
	waited := cmd.Wait()
	check(limit.Err())
	check(err)
	check(killed)
	status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	require(waited != nil && ok && status.Signaled() && status.Signal() == syscall.SIGKILL && got.Phase == phase, "unexpected worker termination")
	log.Printf("worker killed phase=%s payload_sha256=%x", phase, got.Digest)
	return got.Digest
}

func readRecord(key string) string {
	data := must(json.Marshal([]string{key, ""}))
	r := must(httpLocal.Post(storeOrigin+"/lookup", "application/json", bytes.NewReader(data)))
	defer r.Body.Close()
	b := must(io.ReadAll(io.LimitReader(r.Body, 16385)))
	require(r.StatusCode == 200 && len(b) <= 16384, "receipt lookup failed")
	return string(b)
}

func recoverIntent(flow *session) {
	for _, key := range []string{"reserve", "audit-reserve", "uncertain", "audit-uncertain"} {
		require(readRecord(key) == intent, "missing durable intent: "+key)
	}
	require(readRecord("posted") == "", "unexpected terminal state")
	flow.advance(0, 0, 1)
	flow.advance(0, 1, 1)
}

func authoritative(client tb.Client, expected tb.Transfer) tb.Transfer {
	rows := must(client.LookupTransfers([]tb.Uint128{expected.ID}))
	require(len(rows) == 1, "missing authoritative transfer")
	expected.Timestamp = rows[0].Timestamp
	require(rows[0] == expected, "authoritative transfer mismatch")
	return rows[0]
}

func take(ctx context.Context, ch *amqp.Channel, expected tb.Transfer) (amqp.Delivery, event) {
	d := fetch(ctx, ch, queue)
	e, valid := parse(d.Body)
	if !valid || !matches(e, expected) {
		records.quarantine(d, "invalid")
		panic("unexpected CDC identity")
	}
	return d, e
}

func projection(e event) string {
	return fmt.Sprintf("projection-%s-%s-%s", e.Timestamp, e.Type, e.Transfer.ID)
}

func worker(ctx context.Context, flow *session, phase string, transfer tb.Transfer) {
	switch phase {
	case beforeSend:
		require(authorised(transfer, readRecord), "unapproved reservation")
		require(store("reserve", intent) == "created", "reservation")
		flow.advance(0, 0, 1)
		require(store("uncertain", intent) == "created", "dispatch")
		flow.advance(0, 1, 1)
		stopAt(phase, []byte(intent))
	case afterSend:
		require(authorised(transfer, readRecord), "unapproved submission")
		recoverIntent(flow)
		flow.advance(0, 2, 1)
		client := must(tb.NewClient(tb.ToUint128(0), "127.0.0.1:3000"))
		defer client.Close()
		require(must(client.CreateTransfers([]tb.Transfer{transfer}))[0].Status == tb.TransferCreated, "first submission")
		// Kill the sender before a successful posting can be recorded locally.
		stopAt(phase, []byte(intent))
	case beforeCommit, afterCommit:
		conn := must(dialBroker(broker))
		defer conn.Close()
		ch := must(conn.Channel())
		client := must(tb.NewClient(tb.ToUint128(0), "127.0.0.1:3000"))
		defer client.Close()
		d, e := take(ctx, ch, authoritative(client, transfer))
		require(e.Transfer.ID.String() == "102" && e.Transfer.Amount.String() == "2500" && e.Debit.ID.String() == "2" && e.Credit.ID.String() == "3", "unexpected transfer")
		flow.advance(1, 0, 1)
		key := projection(e)
		for _, prefix := range []string{"", "audit-", "inbox-"} {
			require(readRecord(prefix+key) == "", "premature effect")
		}
		if phase == afterCommit {
			require(d.Redelivered, "before-commit delivery not returned")
			require(store(key, string(d.Body)) == "created", "first receipt")
			flow.advance(1, 1, 3)
		}
		stopAt(phase, d.Body)
	default:
		panic("unknown worker phase")
	}
}

// Release two identical retries and one collision together. Every goroutine
// owns its state copy. Only identical requests can reach the ledger.
func raceRetries(flow session, client tb.Client, transfer tb.Transfer) {
	// Copies of session share one wazero Function. Serialise only its Call.
	// Store requests and ledger submissions must still overlap.
	var decision sync.Mutex
	start := make(chan struct{})
	results := make(chan string, 3)
	for _, payload := range []string{intent, intent, "synthetic/gbp/cluster-0/transfer-102/2/3/2501/1"} {
		go func(local session) {
			<-start
			result := store("reserve", payload)
			if payload != intent {
				require(result == "conflict", "accepted altered amount")
			} else {
				require(result == "duplicate", "retry identity")
				require(authorised(transfer, readRecord), "unapproved retry")
				decision.Lock()
				local.advance(0, 2, 1)
				decision.Unlock()
				require(must(client.CreateTransfers([]tb.Transfer{transfer}))[0].Status == tb.TransferExists, "retry posted a second transfer")
			}
			results <- result
		}(flow)
	}
	close(start)
	counts := map[string]int{}
	for range 3 {
		counts[<-results]++
	}
	require(counts["duplicate"] == 2 && counts["conflict"] == 1, counts)
	log.Printf("reservation retries duplicate=%d conflict=%d", counts["duplicate"], counts["conflict"])
}
