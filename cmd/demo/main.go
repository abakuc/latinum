// Command demo exercises a fixed, synthetic, single-transfer fixture in an
// isolated network namespace. It accepts no cloud endpoints or credentials.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/tetratelabs/wazero"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

const queue = "latinum.cdc.projections"
const exchange = "latinum.cdc"
const broker = "amqp://fixture:fixture@127.0.0.1:5672/"
const intent = "synthetic/gbp/cluster-0/transfer-102/2/3/2500/1"

var httpLocal = &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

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
	r := must(httpLocal.Post("http://127.0.0.1:8888/commit", "application/json", bytes.NewReader(data)))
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
	check(ch.QueueBind(queue, "", exchange, false, nil))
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
	if json.Unmarshal(body, &e) != nil {
		return e, false
	}
	if !nonzero(e.Debit.ID) || !nonzero(e.Credit.ID) || e.Debit.ID == e.Credit.ID || !nonzero(e.Transfer.Amount) || !nonzero(e.Transfer.ID) {
		return e, false
	}
	ts, err := strconv.ParseUint(e.Timestamp, 10, 64)
	return e, err == nil && ts > 0 && e.Type == "single_phase" && e.Ledger == 1 && e.Transfer.Code == 1 && e.Transfer.Timestamp == e.Timestamp
}
func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	wasm := must(rt.Instantiate(ctx, must(os.ReadFile("/app/decisions.wasm"))))
	flow := session{ctx: ctx, decide: wasm.ExportedFunction("decide")}
	require(loopbackOnly(), "refusing non-isolated network")
	flow.advance(2, 0, 3)
	var conn *amqp.Connection
	for ctx.Err() == nil {
		r, err := httpLocal.Get("http://127.0.0.1:8888/ready")
		if err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				conn, err = amqp.Dial(broker)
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
	client := must(tb.NewClient(tb.ToUint128(0), "127.0.0.1:3000"))
	defer client.Close()
	id := tb.ToUint128
	for _, a := range must(client.CreateAccounts([]tb.Account{{ID: id(1), Ledger: 1, Code: 1}, {ID: id(2), Ledger: 1, Code: 1}, {ID: id(3), Ledger: 1, Code: 1}})) {
		require(a.Status == tb.AccountCreated, a.Status)
	}
	bridge := exec.CommandContext(ctx, "/app/tigerbeetle", "amqp", "--addresses=127.0.0.1:3000", "--cluster=0", "--host=127.0.0.1", "--vhost=/", "--user=fixture", "--password=fixture", "--publish-exchange="+exchange)
	bridge.Stderr = os.Stderr
	check(bridge.Start())
	defer func() { cancel(); _ = bridge.Wait() }()
	seed := tb.Transfer{ID: id(101), Ledger: 1, Code: 1, DebitAccountID: id(1), CreditAccountID: id(2), Amount: id(10000)}
	transfer := tb.Transfer{ID: id(102), Ledger: 1, Code: 1, DebitAccountID: id(2), CreditAccountID: id(3), Amount: id(2500)}
	require(must(client.CreateTransfers([]tb.Transfer{seed}))[0].Status == tb.TransferCreated, "seed")
	take := func() (amqp.Delivery, event) {
		for ctx.Err() == nil {
			d, ok, err := ch.Get(queue, false)
			check(err)
			if !ok {
				time.Sleep(150 * time.Millisecond)
				continue
			}
			e, valid := parse(d.Body)
			if !valid {
				check(d.Reject(false))
				panic("unexpected CDC structure")
			}
			return d, e
		}
		panic(ctx.Err())
	}
	d, seedEvent := take()
	require(seedEvent.Transfer.ID.String() == "101" && seedEvent.Transfer.Amount.String() == "10000", seedEvent)
	require(store("fixture-seed", string(d.Body)) == "created", "seed receipt")
	check(d.Ack(false))
	flow.advance(2, 1, 1)
	require(store("reserve", intent) == "created", "reservation")
	flow.advance(0, 0, 1)
	require(store("uncertain", intent) == "created", "dispatch")
	flow.advance(0, 1, 1)
	// Suppress the first response at the client boundary.
	_ = must(client.CreateTransfers([]tb.Transfer{transfer}))
	require(store("reserve", intent+"/changed") == "conflict", "payload collision")
	require(store("reserve", intent) == "duplicate", "retry identity")
	flow.advance(0, 2, 1)
	require(must(client.CreateTransfers([]tb.Transfer{transfer}))[0].Status == tb.TransferExists, "retry")
	actual := must(client.LookupTransfers([]tb.Uint128{transfer.ID}))[0]
	transfer.Timestamp = actual.Timestamp
	require(actual == transfer, "authoritative mismatch")
	flow.advance(0, 3, 1)
	require(store("posted", intent) == "created", "outcome")
	d, e := take()
	require(e.Transfer.ID.String() == "102" && e.Transfer.Amount.String() == "2500" && e.Debit.ID.String() == "2" && e.Credit.ID.String() == "3" && e.Timestamp == strconv.FormatUint(actual.Timestamp, 10), e)
	flow.advance(1, 0, 1)
	key := fmt.Sprintf("projection-%s-%s-%s", e.Timestamp, e.Type, e.Transfer.ID)
	require(store(key, string(d.Body)) == "created", "first receipt")
	flow.advance(1, 1, 3)
	// Lose the channel before acknowledging the durable write.
	check(ch.Close())
	ch = must(conn.Channel())
	retry, _ := take()
	require(retry.Redelivered && bytes.Equal(d.Body, retry.Body), "expected broker redelivery")
	require(store(key, string(retry.Body)) == "duplicate", "duplicate receipt")
	flow.advance(1, 2, 1)
	require(store(key, "changed") == "conflict", "changed event")
	flow.advance(1, 3, 1)
	check(retry.Ack(false))
	balances := must(client.LookupAccounts([]tb.Uint128{id(2), id(3)}))
	require(len(balances) == 2 && balances[0].ID == id(2) && balances[0].CreditsPosted == id(10000) && balances[0].DebitsPosted == id(2500) && balances[1].ID == id(3) && balances[1].CreditsPosted == id(2500) && balances[1].DebitsPosted == id(0), "unexpected balances")
	flow.advance(2, 2, 0)
	log.Printf("synthetic transfer %s committed at %s, redelivery reconciled, balances 7500 and 2500", e.Transfer.ID, e.Timestamp)
}
