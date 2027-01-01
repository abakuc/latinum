// Package cdc binds the isolated local broker and control store to the sender.
// All addresses are fixed. Live endpoints and credentials are unsupported.
package cdc

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abakuc/latinum/internal/batch"
	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const exchange = "latinum.connected"
const queue = exchange + ".projection"

// deadLetters receives every rejected projection delivery through the
// default exchange. Its copy carries RabbitMQ's x-death header.
const deadLetters = queue + ".dlq"

// Quarantine records keep the original bytes only up to the size the
// consumer would ever parse; larger bodies survive in the dead-letter copy.
const quarantineBytes = 8192

var (
	errReceipt  = errors.New("unverified provider receipt")
	errConflict = errors.New("conflicting provider receipt")
	errRoute    = errors.New("dead-letter route unverified")
)

// refusal marks a delivery that no retry can make acceptable. It is
// quarantined and dead-lettered; the consumer then continues.
type refusal string

func (r refusal) Error() string { return "refused projection delivery: " + string(r) }

// Transient failures back off and retry before the delivery is dead-lettered
// as unavailable. The delay doubles after each attempt.
type retryPolicy struct {
	attempts int
	delay    time.Duration
}

var defaultRetry = retryPolicy{attempts: 5, delay: 200 * time.Millisecond}

// The consumer needs exact transfer lookup only.
type transfers interface {
	LookupTransfers([]tb.Uint128) ([]tb.Transfer, error)
}

// queues is the part of the AMQP channel the consumer loop uses.
type queues interface {
	Get(string, bool) (amqp.Delivery, bool, error)
	QueueDeclarePassive(string, bool, bool, bool, bool, amqp.Table) (amqp.Queue, error)
}

type Stream struct {
	Profile  string
	client   transfers
	Ledgers  map[uint32]string
	conn     *amqp.Connection
	ch       *amqp.Channel
	broker   queues
	stop     context.CancelFunc
	Failure  chan error
	http     *http.Client
	store    string
	retry    retryPolicy
	mu       sync.Mutex
	observed map[string]string
}

func isolated() bool {
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) == 0 {
		return false
	}
	for _, v := range interfaces {
		if v.Flags&net.FlagLoopback == 0 {
			return false
		}
	}
	return true
}
func Start(parent context.Context, profile, bin, addr string, client tb.Client, ledgers map[uint32]string) (*Stream, error) {
	if !isolated() || profile != "aws" && profile != "gcp" && profile != "cloudflare" && profile != "postgres" {
		return nil, errReceipt
	}
	ctx, cancel := context.WithCancel(parent)
	s := newStream(profile, client, ledgers, cancel)
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	if err := s.open(ctx); err != nil {
		return nil, err
	}
	if err := newBridge(s.conn, bin, addr, os.Stderr).run(ctx, s.Failure); err != nil {
		return nil, err
	}
	ok = true
	go func() { s.Failure <- s.consume(ctx) }()
	return s, nil
}
func newStream(profile string, client transfers, ledgers map[uint32]string, cancel context.CancelFunc) *Stream {
	return &Stream{Profile: profile, client: client, Ledgers: ledgers, stop: cancel, Failure: make(chan error, 2), observed: map[string]string{},
		store: "http://127.0.0.1:8888/", retry: defaultRetry,
		http: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return errReceipt }}}
}

// open connects to the fixed local broker, declares the projection queue with
// its dead-letter route and verifies the route before any event can arrive.
// RabbitMQ refuses to redeclare a queue with different arguments, so a queue
// created by an earlier release without the route fails closed here.
func (s *Stream) open(ctx context.Context) error {
	var err error
	s.conn, err = amqp.Dial("amqp://fixture:fixture@127.0.0.1:5672/")
	if err != nil {
		return err
	}
	s.ch, err = s.conn.Channel()
	if err != nil {
		return err
	}
	s.broker = s.ch
	if err = s.ch.ExchangeDeclare(exchange, "fanout", true, false, false, false, nil); err != nil {
		return err
	}
	dead, err := s.ch.QueueDeclare(deadLetters, true, false, false, false, nil)
	if err != nil {
		return err
	}
	live, err := s.ch.QueueDeclare(queue, true, false, false, false, amqp.Table{"x-dead-letter-exchange": "", "x-dead-letter-routing-key": deadLetters})
	if err != nil {
		return fmt.Errorf("%w: projection queue must route to %s; recreate the lab broker: %v", errRoute, deadLetters, err)
	}
	if err = s.ch.QueueBind(queue, "", exchange, false, nil); err != nil {
		return err
	}
	if live.Messages > 0 || dead.Messages > 0 {
		// A retained backlog must not be reordered behind a probe. The
		// declaration above has already proved the route's arguments.
		log.Printf("projection dead-letter route declared; probe skipped with %d retained and %d dead-lettered", live.Messages, dead.Messages)
		return nil
	}
	return s.probe(ctx)
}

// probe sends one marker through the projection queue, rejects it and
// requires the identical bytes, with an x-death header, on the dead-letter
// queue. Both queues are empty and the bridge has not started.
func (s *Stream) probe(ctx context.Context) error {
	marker := make([]byte, 16)
	if _, err := rand.Read(marker); err != nil {
		return err
	}
	body := []byte(fmt.Sprintf("latinum-dead-letter-probe-%x", marker))
	if err := s.ch.PublishWithContext(ctx, "", queue, false, false, amqp.Publishing{DeliveryMode: amqp.Persistent, Body: body}); err != nil {
		return err
	}
	d, err := s.await(ctx, queue)
	if err != nil || !bytes.Equal(d.Body, body) {
		return fmt.Errorf("%w: probe not delivered: %v", errRoute, err)
	}
	if err = d.Reject(false); err != nil {
		return err
	}
	d, err = s.await(ctx, deadLetters)
	if err != nil || !bytes.Equal(d.Body, body) || d.Headers["x-death"] == nil {
		return fmt.Errorf("%w: probe not dead-lettered: %v", errRoute, err)
	}
	log.Print("projection dead-letter route verified")
	return d.Ack(false)
}

func (s *Stream) await(ctx context.Context, name string) (amqp.Delivery, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		d, ok, err := s.broker.Get(name, false)
		if err != nil || ok {
			return d, err
		}
		if time.Now().After(deadline) {
			return d, errors.New("timed out waiting on " + name)
		}
		select {
		case <-ctx.Done():
			return d, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *Stream) Close() {
	s.stop()
	if s.conn != nil {
		s.conn.Close()
	}
	s.http.CloseIdleConnections()
}
func (s *Stream) request(path, key, value string) (string, error) {
	b, _ := json.Marshal([]string{key, value})
	r, err := s.http.Post(s.store+path, "application/json", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 16385))
	if err != nil || len(data) > 16384 || r.StatusCode != 200 {
		return "", errReceipt
	}
	return string(data), nil
}

// Put returns only after the conditional record and every side row agree.
func (s *Stream) Put(key, value, side string) error {
	outcome, err := s.request("commit", key, value)
	if err != nil {
		return err
	}
	if outcome == "conflict" {
		return errConflict
	}
	if outcome != "created" && outcome != "duplicate" {
		return errReceipt
	}
	for _, prefix := range []string{"", "audit-", side} {
		v, err := s.request("lookup", prefix+key, "")
		if err != nil || v != value {
			return errReceipt
		}
	}
	return nil
}

type event struct {
	Type, Timestamp string
	Ledger          uint32
	Transfer        struct {
		ID, Amount json.Number
		Timestamp  string
		Code       uint16
	}
	Debit  struct{ ID json.Number } `json:"debit_account"`
	Credit struct{ ID json.Number } `json:"credit_account"`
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
func kindOf(x tb.Transfer) string {
	kind := "single_phase"
	flags := x.TransferFlags()
	if flags.Pending {
		kind = "two_phase_pending"
	} else if flags.PostPendingTransfer {
		kind = "two_phase_posted"
	}
	return kind
}
func matches(e event, x tb.Transfer) bool {
	return x.Timestamp > 0 && e.Type == kindOf(x) && e.Timestamp == strconv.FormatUint(x.Timestamp, 10) && e.Transfer.Timestamp == e.Timestamp && e.Transfer.Code == x.Code && e.Ledger == x.Ledger && e.Transfer.ID.String() == x.ID.BigInt().String() && e.Transfer.Amount.String() == x.Amount.BigInt().String() && e.Debit.ID.String() == x.DebitAccountID.BigInt().String() && e.Credit.ID.String() == x.CreditAccountID.BigInt().String()
}

// handle returns a refusal for a delivery that can never be accepted and a
// plain error for one that may succeed later.
func (s *Stream) handle(body []byte) (string, string, error) {
	var e event
	if !unambiguous(body) || json.Unmarshal(body, &e) != nil {
		return "", "", refusal("malformed")
	}
	seal := e.Ledger == batch.SealLedger
	if s.Ledgers[e.Ledger] == "" && !seal {
		return "", "", refusal("ledger")
	}
	n, ok := new(big.Int).SetString(e.Transfer.ID.String(), 10)
	if !ok || n.Sign() <= 0 || n.BitLen() > 128 {
		return "", "", refusal("identity")
	}
	rows, err := s.client.LookupTransfers([]tb.Uint128{tb.BigIntToUint128(n)})
	if err != nil {
		return "", "", err
	}
	// The bridge publishes only committed transfers, so an absent or
	// different transfer cannot appear later.
	if len(rows) != 1 || !matches(e, rows[0]) {
		return "", "", refusal("mismatch")
	}
	// A seal closes a part of a journal. It is no payment, so it has no receipt.
	if seal {
		if rows[0].Code != batch.SealCode {
			return "", "", refusal("ledger")
		}
		return n.String(), "", nil
	}
	key := fmt.Sprintf("projection-7001-%d-%s-%s-%s", e.Ledger, e.Type, e.Timestamp, n)
	if err = s.Put(key, string(body), "inbox-"); errors.Is(err, errConflict) {
		return "", "", refusal("conflict")
	} else if err != nil {
		return "", "", err
	}
	return n.String(), fmt.Sprintf("%x", sha256.Sum256(body)), nil
}

// consume stops only on broker, channel or dead-letter route failure, or on
// cancellation. A refused or undeliverable event never stops it.
func (s *Stream) consume(ctx context.Context) error {
	for ctx.Err() == nil {
		d, ok, err := s.broker.Get(queue, false)
		if err != nil {
			return err
		}
		if !ok {
			time.Sleep(60 * time.Millisecond)
			continue
		}
		if err = s.deliver(ctx, d); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// deliver acknowledges only after the receipt and its side rows read back.
// Until then the broker retains the delivery, including across cancellation.
func (s *Stream) deliver(ctx context.Context, d amqp.Delivery) error {
	delay := s.retry.delay
	for attempt := 1; ; attempt++ {
		id, digest, err := s.handle(d.Body)
		if err == nil {
			if err = d.Ack(false); err != nil {
				return err
			}
			if digest != "" {
				s.mu.Lock()
				s.observed[id] = digest
				s.mu.Unlock()
			}
			return nil
		}
		var refused refusal
		if errors.As(err, &refused) {
			return s.deadLetter(ctx, d, string(refused))
		}
		if attempt >= s.retry.attempts {
			log.Printf("projection delivery unavailable after %d attempts: %v", attempt, err)
			return s.deadLetter(ctx, d, "unavailable")
		}
		log.Printf("projection delivery deferred attempt=%d: %v", attempt, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}
}

// deadLetter preserves the original bytes before rejecting the delivery: in a
// quarantine record and its audit copy when the store accepts them, and in
// every case in the durable dead-letter queue, whose arrival it verifies.
func (s *Stream) deadLetter(ctx context.Context, d amqp.Delivery, reason string) error {
	digest := fmt.Sprintf("%x", sha256.Sum256(d.Body))
	key := "quarantine-" + reason + "-" + digest
	payload := reason + ":" + base64.StdEncoding.EncodeToString(d.Body)
	if len(d.Body) > quarantineBytes {
		payload = fmt.Sprintf("%s:oversize:%d", reason, len(d.Body))
	}
	stored := s.Put(key, payload, "audit-")
	before, err := s.broker.QueueDeclarePassive(deadLetters, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", errRoute, err)
	}
	if err = d.Reject(false); err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		after, err := s.broker.QueueDeclarePassive(deadLetters, true, false, false, false, nil)
		if err != nil {
			return fmt.Errorf("%w: %v", errRoute, err)
		}
		if after.Messages > before.Messages {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: %s delivery %s not dead-lettered", errRoute, reason, digest)
		}
		select {
		case <-ctx.Done():
			// Already rejected: record it even though shutdown cut the check short.
			log.Printf("projection rejected reason=%s sha256=%s dead-letter check interrupted by shutdown", reason, digest)
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if stored != nil {
		log.Printf("projection dead-lettered reason=%s sha256=%s quarantine=unavailable: %v", reason, digest, stored)
	} else {
		log.Printf("projection dead-lettered reason=%s sha256=%s quarantine=%s", reason, digest, key)
	}
	return nil
}
func (s *Stream) Receipt(id string) string { s.mu.Lock(); defer s.mu.Unlock(); return s.observed[id] }

func (s *Stream) Verify(x tb.Transfer) error {
	id := x.ID.BigInt().String()
	if s.Receipt(id) != "" {
		return nil
	}
	// A restarted sender may have missed the live ACK. Read the exact
	// persisted record and its audit and inbox companions before using it.
	key := fmt.Sprintf("projection-7001-%d-%s-%d-%s", x.Ledger, kindOf(x), x.Timestamp, id)
	raw, err := s.request("lookup", key, "")
	if err != nil || raw == "" {
		return errReceipt
	}
	var e event
	if !unambiguous([]byte(raw)) || json.Unmarshal([]byte(raw), &e) != nil || !matches(e, x) {
		return errReceipt
	}
	for _, prefix := range []string{"audit-", "inbox-"} {
		v, err := s.request("lookup", prefix+key, "")
		if err != nil || v != raw {
			return errReceipt
		}
	}
	s.mu.Lock()
	s.observed[id] = fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	s.mu.Unlock()
	return nil
}
