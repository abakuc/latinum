// Command demo exercises a fixed, synthetic, single-transfer fixture in an
// isolated network namespace. It accepts no cloud endpoints or credentials.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log"
	"math/big"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/abakuc/latinum/internal/cdc"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/tetratelabs/wazero"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const queue = "latinum.cdc.projections"
const exchange = "latinum.cdc"
const broker = "amqp://fixture:fixture@127.0.0.1:5672/"
const intent = "synthetic/gbp/cluster-0/transfer-102/2/3/2500/1"

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
func check(err error) {
	if err != nil {
		panic(err)
	}
}
func require(ok bool, detail any) {
	if !ok {
		panic(detail)
	}
}

func store(key, value string) string {
	data := must(json.Marshal([]string{key, value}))
	r := must(httpLocal.Post(storeOrigin+"/commit", "application/json", bytes.NewReader(data)))
	defer r.Body.Close()
	b := must(io.ReadAll(io.LimitReader(r.Body, 256)))
	require(r.StatusCode == 200, string(b))
	return string(b)
}
func topology(ch *amqp.Channel) {
	check(ch.ExchangeDeclare(exchange, "fanout", true, false, false, false, nil))
	_, err := ch.QueueDeclare(queue+".dlq", true, false, false, false, nil)
	check(err)
	_, err = ch.QueueDeclare(queue, true, false, false, false, amqp.Table{"x-dead-letter-exchange": "", "x-dead-letter-routing-key": queue + ".dlq"})
	check(err)
}

type event struct {
	Type      string
	Timestamp string
	Ledger    uint32
	Transfer  struct {
		ID, Amount json.Number
		Code       uint16
		Timestamp  string
	}
	Debit  struct{ ID json.Number } `json:"debit_account"`
	Credit struct{ ID json.Number } `json:"credit_account"`
}

func nonzero(s json.Number) bool {
	if len(s) == 0 || len(s) > 39 {
		return false
	}
	n, ok := new(big.Int).SetString(s.String(), 10)
	return ok && n.Sign() > 0 && n.BitLen() <= 128 && n.String() == s.String()
}

func parse(body []byte) (event, bool) {
	var e event
	if !unambiguous(body) || json.Unmarshal(body, &e) != nil {
		return e, false
	}
	if !nonzero(e.Debit.ID) || !nonzero(e.Credit.ID) || e.Debit.ID == e.Credit.ID || !nonzero(e.Transfer.Amount) || !nonzero(e.Transfer.ID) {
		return e, false
	}
	ts, err := strconv.ParseUint(e.Timestamp, 10, 64)
	return e, err == nil && ts > 0 && e.Timestamp == strconv.FormatUint(ts, 10) && e.Type == "single_phase" && e.Ledger == 1 && e.Transfer.Code == 1 && e.Transfer.Timestamp == e.Timestamp
}
func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	wasm := must(rt.Instantiate(ctx, must(os.ReadFile("/app/decisions.wasm"))))
	flow := session{ctx: ctx, decide: &decisionHandle{fn: wasm.ExportedFunction("decide")}}
	require(loopbackOnly(), "refusing non-isolated network")
	flow.advance(2, 0, 3)
	id := tb.ToUint128
	transfer := tb.Transfer{ID: id(102), Ledger: 1, Code: 1, DebitAccountID: id(2), CreditAccountID: id(3), Amount: id(2500)}
	if len(os.Args) > 1 {
		worker(ctx, &flow, os.Args[1], transfer)
		return
	}
	var conn *amqp.Connection
	for ctx.Err() == nil {
		r, err := httpLocal.Get(storeOrigin + "/ready")
		if err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				conn, err = dialBroker(broker)
				if err == nil {
					break
				}
			}
		}
		time.Sleep(time.Second)
	}
	check(ctx.Err())
	defer conn.Close()
	ch := must(conn.Channel())
	topology(ch)
	readiness(&flow, ch)
	client := must(tb.NewClient(tb.ToUint128(0), "127.0.0.1:3000"))
	defer client.Close()
	// No account can go into minus on its normal side.
	issuer := tb.AccountFlags{CreditsMustNotExceedDebits: true}.ToUint16()
	holder := tb.AccountFlags{DebitsMustNotExceedCredits: true}.ToUint16()
	for _, a := range must(client.CreateAccounts([]tb.Account{{ID: id(1), Ledger: 1, Code: 1, Flags: issuer}, {ID: id(2), Ledger: 1, Code: 1, Flags: holder}, {ID: id(3), Ledger: 1, Code: 1, Flags: holder}})) {
		require(a.Status == tb.AccountCreated, a.Status)
	}
	args := []string{"amqp", "--addresses=127.0.0.1:3000", "--cluster=0", "--host=127.0.0.1", "--vhost=/", "--user=fixture", "--password=fixture", "--publish-exchange=" + exchange}
	args = append(args, must(cdc.Position(ctx, conn, "/app/tigerbeetle", 0))...)
	bridge := exec.CommandContext(ctx, "/app/tigerbeetle", args...)
	bridge.Stderr = os.Stderr
	check(bridge.Start())
	defer func() { cancel(); _ = bridge.Wait() }()
	seed := tb.Transfer{ID: id(101), Ledger: 1, Code: 1, DebitAccountID: id(1), CreditAccountID: id(2), Amount: id(10000)}
	require(must(client.CreateTransfers([]tb.Transfer{seed}))[0].Status == tb.TransferCreated, "seed")
	d, seedEvent := take(ctx, ch, authoritative(client, seed))
	require(seedEvent.Transfer.ID.String() == "101" && seedEvent.Transfer.Amount.String() == "10000", seedEvent)
	require(store("fixture-seed", string(d.Body)) == "created", "seed receipt")
	require(readRecord("fixture-seed") == string(d.Body) && readRecord("audit-fixture-seed") == string(d.Body), "incomplete seed receipt")
	check(d.Ack(false))
	flow.advance(2, 1, 1)
	binding := sha256.Sum256([]byte(intent))
	require(interrupt(ctx, beforeSend) == binding, "sender binding")
	require(len(must(client.LookupTransfers([]tb.Uint128{transfer.ID}))) == 0, "posted before send")
	require(interrupt(ctx, afterSend) == binding, "retry binding")
	recoverIntent(&flow)
	raceRetries(flow, client, transfer)
	actual := must(client.LookupTransfers([]tb.Uint128{transfer.ID}))[0]
	transfer.Timestamp = actual.Timestamp
	require(actual == transfer, "authoritative mismatch")
	flow.advance(0, 3, 1)
	require(store("posted", intent) == "created", "outcome")
	require(readRecord("outbox-posted") == intent && readRecord("audit-posted") == intent, "terminal write set")
	first := interrupt(ctx, beforeCommit)
	second := interrupt(ctx, afterCommit)
	retry, e := take(ctx, ch, actual)
	require(retry.Redelivered && first == second && second == sha256.Sum256(retry.Body), "expected identical broker redelivery")
	require(e.Timestamp == strconv.FormatUint(actual.Timestamp, 10), "ledger timestamp mismatch")
	key := projection(e)
	for _, prefix := range []string{"", "audit-", "inbox-"} {
		require(readRecord(prefix+key) == string(retry.Body), "missing committed receipt")
	}
	flow.advance(1, 0, 1)
	flow.advance(1, 1, 3)
	require(store(key, string(retry.Body)) == "duplicate", "duplicate receipt")
	flow.advance(1, 2, 1)
	require(store(key, "changed") == "conflict", "changed event")
	require(records.verified(key, retry.Body), "changed receipt before ack")
	flow.advance(1, 3, 1)
	check(retry.Ack(false))
	challenges(&flow, ch, e, retry.Body, d.Body, seedEvent)
	require(authoritative(client, transfer) == actual, "posting changed after replay")
	balances := must(client.LookupAccounts([]tb.Uint128{id(2), id(3)}))
	require(len(balances) == 2 && balances[0].ID == id(2) && balances[0].CreditsPosted == id(10000) && balances[0].DebitsPosted == id(2500) && balances[1].ID == id(3) && balances[1].CreditsPosted == id(2500) && balances[1].DebitsPosted == id(0), "unexpected balances")
	flow.advance(2, 2, 0)
	log.Printf("synthetic transfer %s committed at %s, redelivery reconciled, balances 7500 and 2500", e.Transfer.ID, e.Timestamp)
}
