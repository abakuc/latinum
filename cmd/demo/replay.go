package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// The fixture handles one immutable posting. Transfer identity must be
// established before the first write, not inferred from a broker delivery tag.
func matches(e event, tr tb.Transfer) bool {
	return tr.Timestamp != 0 && e.Timestamp == strconv.FormatUint(tr.Timestamp, 10) &&
		e.Transfer.Timestamp == e.Timestamp && e.Type == "single_phase" &&
		e.Ledger == tr.Ledger && e.Transfer.Code == tr.Code &&
		e.Transfer.ID.String() == tr.ID.BigInt().String() &&
		e.Transfer.Amount.String() == tr.Amount.BigInt().String() &&
		e.Debit.ID.String() == tr.DebitAccountID.BigInt().String() &&
		e.Credit.ID.String() == tr.CreditAccountID.BigInt().String()
}

// encoding/json accepts duplicate and case-insensitive field aliases.
// Refuse ambiguous inputs before decoding them into the keyed receipt.
func unambiguous(body []byte) bool {
	if len(body) > 8192 {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var visit func(int) bool
	visit = func(depth int) bool {
		if depth > 16 {
			return false
		}
		token, err := dec.Token()
		if err != nil {
			return false
		}
		delim, container := token.(json.Delim)
		if !container {
			return true
		}
		seen := map[string]bool{}
		for dec.More() {
			if delim == '{' {
				k, err := dec.Token()
				key, ok := k.(string)
				if err != nil || !ok || strings.ToLower(key) != key || seen[key] {
					return false
				}
				seen[key] = true
			}
			if !visit(depth + 1) {
				return false
			}
		}
		_, err = dec.Token()
		return err == nil
	}
	return visit(0)
}

func fetch(ctx context.Context, ch *amqp.Channel, name string) amqp.Delivery {
	for ctx.Err() == nil {
		d, ok, err := ch.Get(name, false)
		check(err)
		if ok {
			return d
		}
		time.Sleep(100 * time.Millisecond)
	}
	panic(ctx.Err())
}

type receipts struct {
	put func(string, string) string
	get func(string) string
}

var records = receipts{store, readRecord}

func (r receipts) verified(key string, body []byte) bool {
	return len(body) > 0 && r.get(key) == string(body) && r.get("audit-"+key) == string(body) && r.get("inbox-"+key) == string(body)
}

// A storage failure leaves the broker delivery outstanding. Rejection is
// allowed only after a durable, byte-exact copy exists outside RabbitMQ.
func (r receipts) quarantine(d amqp.Delivery, reason string) string {
	key := fmt.Sprintf("quarantine-%x", sha256.Sum256(d.Body))
	payload := reason + ":" + base64.StdEncoding.EncodeToString(d.Body)
	result := r.put(key, payload)
	require(result == "created" || result == "duplicate", "quarantine collision")
	require(r.get(key) == payload && r.get("audit-"+key) == payload, "incomplete quarantine")
	check(d.Reject(false))
	return result
}

// A refused delivery must preserve the entire Wasm state including evidence bits.
func (s *session) refused(event uint64) {
	previous := s.state[1]
	result := must(s.decide.Call(s.ctx, 1, previous, event, 0))
	require(len(result) == 1 && result[0] == previous, "expected unchanged delivery refusal")
}

func handleReplay(flow *session, d amqp.Delivery, original event, body, seed []byte) (string, string) {
	key := projection(original)
	require(records.verified(key, body), "original receipt missing")
	incoming, ok := parse(d.Body)
	if !ok || projection(incoming) != key {
		fresh := session{ctx: flow.ctx, decide: flow.decide}
		fresh.refused(0)
		reason := "invalid"
		if ok && bytes.Equal(d.Body, seed) && readRecord("fixture-seed") == string(seed) {
			reason = "stale"
		}
		return reason, records.quarantine(d, reason)
	}
	if !bytes.Equal(d.Body, body) {
		flow.refused(4)
		require(store(key, string(d.Body)) == "conflict", "changed receipt accepted")
		require(records.verified(key, body), "changed original receipt")
		return "conflict", records.quarantine(d, "conflict")
	}
	flow.advance(1, 4, 1)
	require(store(key, string(d.Body)) == "duplicate", "new effect on replay")
	require(records.verified(key, body), "incomplete replay receipt")
	flow.advance(1, 3, 1)
	check(d.Ack(false))
	return "duplicate", "duplicate"
}

func challenges(flow *session, ch *amqp.Channel, original event, body, seed []byte, seedEvent event) {
	check(ch.Confirm(false))
	fields := mustMap(body)
	transfer := mustMap(fields["transfer"])
	transfer["amount"] = json.RawMessage(`"2501"`)
	fields["transfer"] = must(json.Marshal(transfer))
	changed := must(json.Marshal(fields))
	foreign := mustMap(body)
	foreign["ledger"] = json.RawMessage("2")
	for _, tc := range []struct {
		body           []byte
		reason, result string
	}{
		{changed, "conflict", "created"}, {changed, "conflict", "duplicate"},
		{seed, "stale", "created"}, {[]byte{0xff, '{'}, "invalid", "created"},
		{must(json.Marshal(foreign)), "invalid", "created"}, {body, "duplicate", "duplicate"},
	} {
		ctx, cancel := context.WithTimeout(flow.ctx, 5*time.Second)
		confirmation := must(ch.PublishWithDeferredConfirmWithContext(ctx, exchange, "", true, false, amqp.Publishing{Body: tc.body, DeliveryMode: amqp.Persistent}))
		require(must(confirmation.WaitContext(ctx)), "broker did not confirm challenge")
		d := fetch(ctx, ch, queue)
		require(bytes.Equal(d.Body, tc.body), "unexpected broker payload")
		reason, result := handleReplay(flow, d, original, body, seed)
		require(reason == tc.reason && result == tc.result, "wrong replay outcome: "+reason+"/"+result)
		if reason != "duplicate" {
			dead := fetch(ctx, ch, queue+".dlq")
			require(bytes.Equal(dead.Body, d.Body) && dead.Headers["x-death"] != nil, "dead letter mismatch")
			check(dead.Ack(false))
		}
		require(records.verified(projection(original), body), "projection changed")
		require(readRecord("fixture-seed") == string(seed) && readRecord("audit-fixture-seed") == string(seed), "seed changed")
		for _, prefix := range []string{"", "audit-", "inbox-"} {
			require(readRecord(prefix+projection(seedEvent)) == "", "stale write")
		}
		log.Printf("broker replay=%s receipt=%s sha256=%x", reason, result, sha256.Sum256(d.Body))
		cancel()
	}
	for _, name := range []string{queue, queue + ".dlq"} {
		q := must(ch.QueueInspect(name))
		require(q.Messages == 0, "unhandled delivery")
	}
}

func mustMap(raw []byte) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	check(json.Unmarshal(raw, &m))
	return m
}
