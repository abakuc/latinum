package main

import (
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

type recorder struct{ rejected, other int }

func (r *recorder) Ack(uint64, bool) error        { r.other++; return nil }
func (r *recorder) Nack(uint64, bool, bool) error { r.other++; return nil }
func (r *recorder) Reject(tag uint64, requeue bool) error {
	if tag == 5 && !requeue {
		r.rejected++
	} else {
		r.other++
	}
	return nil
}

func TestDurableBeforeReject(t *testing.T) {
	for _, mode := range []string{"created", "duplicate", "missing", "wrong audit", "conflict", "failure"} {
		t.Run(mode, func(t *testing.T) {
			a := &recorder{}
			d := amqp.Delivery{Acknowledger: a, DeliveryTag: 5, Body: []byte{255, '{'}}
			rows := map[string]string{}
			r := receipts{
				put: func(k, v string) string {
					if v != "invalid:/3s=" {
						t.Fatal("original bytes lost")
					}
					if mode == "failure" {
						panic("store failure")
					}
					if mode == "conflict" {
						return "conflict"
					}
					if mode != "missing" {
						rows[k] = v
					}
					rows["audit-"+k] = v
					if mode == "wrong audit" {
						rows["audit-"+k] = "changed"
					}
					if mode == "duplicate" {
						return "duplicate"
					}
					return "created"
				},
				get: func(k string) string { return rows[k] },
			}
			defer func() {
				err := recover()
				ok := mode == "created" || mode == "duplicate"
				if (err == nil) != ok || a.other != 0 || a.rejected != map[bool]int{true: 1}[ok] {
					t.Fatalf("mode %s acknowledgements %+v failure %v", mode, a, err)
				}
			}()
			r.quarantine(d, "invalid")
		})
	}
}

func TestCompleteProjection(t *testing.T) {
	for _, bad := range []string{"key", "audit-key", "inbox-key", "none"} {
		r := receipts{get: func(k string) string {
			if k == bad {
				return "changed"
			}
			return "original"
		}}
		if r.verified("key", []byte("original")) != (bad == "none") {
			t.Fatal(bad)
		}
	}
}

func TestCDCBinding(t *testing.T) {
	const body = `{"timestamp":"42","type":"single_phase","ledger":1,"debit_account":{"id":"2"},"credit_account":{"id":"3"},"transfer":{"id":"102","amount":"2500","timestamp":"42","code":1}}`
	id := tb.ToUint128
	tr := tb.Transfer{ID: id(102), Amount: id(2500), Timestamp: 42, Ledger: 1, Code: 1, DebitAccountID: id(2), CreditAccountID: id(3)}
	e, ok := parse([]byte(body))
	if !ok || !matches(e, tr) {
		t.Fatal("expected matching event")
	}
	for _, bad := range []string{
		strings.ReplaceAll(body, "42", "042"),
		strings.Replace(body, `"amount":"2500"`, `"amount":"1","amount":"2500"`, 1),
		strings.Replace(body, `"ledger":1`, `"Ledger":2,"ledger":1`, 1),
		strings.Replace(body, `"id":"102"`, `"\u0069d":"1","id":"102"`, 1),
	} {
		if _, valid := parse([]byte(bad)); valid {
			t.Fatal("ambiguous", bad)
		}
	}
	for _, bad := range []string{
		strings.ReplaceAll(body, "42", "43"),
		strings.Replace(body, "2500", "2501", 1),
		strings.Replace(body, `"id":"2"`, `"id":"4"`, 1),
		strings.Replace(body, "102", "340282366920938463463374607431768211454", 1),
	} {
		if e, ok := parse([]byte(bad)); !ok || matches(e, tr) {
			t.Fatal("wrong binding", bad)
		}
	}
}
