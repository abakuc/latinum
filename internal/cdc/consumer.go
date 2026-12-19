// Package cdc binds the isolated local broker and control store to the sender.
// All addresses are fixed. Live endpoints and credentials are unsupported.
package cdc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const exchange = "latinum.connected"
const queue = exchange + ".projection"

var errReceipt = errors.New("unverified provider receipt")

type Stream struct {
	Profile  string
	client   tb.Client
	Ledgers  map[uint32]string
	conn     *amqp.Connection
	ch       *amqp.Channel
	stop     context.CancelFunc
	Failure  chan error
	http     *http.Client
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
	if !isolated() || profile != "aws" && profile != "gcp" && profile != "cloudflare" {
		return nil, errReceipt
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Stream{Profile: profile, client: client, Ledgers: ledgers, stop: cancel, Failure: make(chan error, 2), observed: map[string]string{},
		http: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return errReceipt }}}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	var err error
	s.conn, err = amqp.Dial("amqp://fixture:fixture@127.0.0.1:5672/")
	if err != nil {
		return nil, err
	}
	s.ch, err = s.conn.Channel()
	if err != nil {
		return nil, err
	}
	if err = s.ch.ExchangeDeclare(exchange, "fanout", true, false, false, false, nil); err != nil {
		return nil, err
	}
	if _, err = s.ch.QueueDeclare(queue, true, false, false, false, nil); err != nil {
		return nil, err
	}
	if err = s.ch.QueueBind(queue, "", exchange, false, nil); err != nil {
		return nil, err
	}
	bridge := exec.CommandContext(ctx, bin, "amqp", "--addresses="+addr, "--cluster=7001", "--host=127.0.0.1", "--vhost=/", "--user=fixture", "--password=fixture", "--publish-exchange="+exchange, "--idle-interval-ms=100")
	bridge.Stderr = os.Stderr
	if err = bridge.Start(); err != nil {
		return nil, err
	}
	ok = true
	go func() { err := bridge.Wait(); s.Failure <- fmt.Errorf("CDC bridge exited: %v", err) }()
	go func() { s.Failure <- s.consume(ctx) }()
	return s, nil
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
	r, err := s.http.Post("http://127.0.0.1:8888/"+path, "application/json", bytes.NewReader(b))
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
func (s *Stream) handle(body []byte) (string, string, error) {
	var e event
	if !unambiguous(body) || json.Unmarshal(body, &e) != nil || s.Ledgers[e.Ledger] == "" {
		return "", "", errReceipt
	}
	n, ok := new(big.Int).SetString(e.Transfer.ID.String(), 10)
	if !ok || n.Sign() <= 0 || n.BitLen() > 128 {
		return "", "", errReceipt
	}
	rows, err := s.client.LookupTransfers([]tb.Uint128{tb.BigIntToUint128(n)})
	if err != nil || len(rows) != 1 || !matches(e, rows[0]) {
		return "", "", errReceipt
	}
	key := fmt.Sprintf("projection-7001-%d-%s-%s-%s", e.Ledger, e.Type, e.Timestamp, n)
	if err = s.Put(key, string(body), "inbox-"); err != nil {
		return "", "", err
	}
	return n.String(), fmt.Sprintf("%x", sha256.Sum256(body)), nil
}
func (s *Stream) consume(ctx context.Context) error {
	for ctx.Err() == nil {
		d, ok, err := s.ch.Get(queue, false)
		if err != nil {
			return err
		}
		if !ok {
			time.Sleep(60 * time.Millisecond)
			continue
		}
		id, digest, err := s.handle(d.Body)
		if err != nil {
			return err
		} // channel closes without ACK so the broker retains the delivery
		if err = d.Ack(false); err != nil {
			return err
		}
		s.mu.Lock()
		s.observed[id] = digest
		s.mu.Unlock()
	}
	return ctx.Err()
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
