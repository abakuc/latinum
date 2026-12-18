package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const storeOrigin = "http://127.0.0.1:8888"

var refusedTarget = errors.New("target outside local fixture")

type localStore struct{ transport http.RoundTripper }

func (s localStore) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Host != "127.0.0.1:8888" {
		return nil, refusedTarget
	}
	switch r.Method + " " + r.URL.String() {
	case "GET " + storeOrigin + "/ready", "POST " + storeOrigin + "/commit", "POST " + storeOrigin + "/lookup":
		return s.transport.RoundTrip(r)
	}
	return nil, refusedTarget
}

type dialContext func(context.Context, string, string) (net.Conn, error)

func exactDial(target string, dial dialContext) dialContext {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != target || !loopbackOnly() {
			return nil, refusedTarget
		}
		return dial(ctx, network, address)
	}
}

var httpLocal = &http.Client{
	Transport:     localStore{&http.Transport{DialContext: exactDial("127.0.0.1:8888", (&net.Dialer{}).DialContext)}},
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return refusedTarget },
}

func dialBroker(uri string) (*amqp.Connection, error) {
	return amqp.DialConfig(uri, amqp.Config{Dial: func(network, address string) (net.Conn, error) {
		if network != "tcp" || address != "127.0.0.1:5672" || !loopbackOnly() {
			return nil, refusedTarget
		}
		return amqp.DefaultDial(5*time.Second)(network, address)
	}})
}

func readiness(flow *session, ch *amqp.Channel) {
	ctx, cancel := context.WithTimeout(flow.ctx, 10*time.Second)
	defer cancel()
	invalid, err := dialBroker("amqp://fixture:expired-fixture@127.0.0.1:5672/")
	// DialConfig can return a partially initialized connection with an error.
	// For a dropped handshake the SDK infers ErrCredentials. The supervisor
	// separately requires RabbitMQ to log an explicit denial for this user.
	if err == nil {
		_ = invalid.Close()
		panic("invalid fixture credentials accepted")
	}
	var denial *amqp.Error
	require(err == amqp.ErrCredentials || (errors.As(err, &denial) && denial.Server && denial.Code == amqp.AccessRefused), err)
	log.Print("readiness: credential handshake failed")

	// On a fresh scope this queue has no binding. RabbitMQ can confirm a
	// mandatory publish even when it also returns the message as unroutable.
	check(ch.Confirm(false))
	returned := ch.NotifyReturn(make(chan amqp.Return, 2))
	probe := []byte("latinum-readiness")
	publish := func() {
		c := must(ch.PublishWithDeferredConfirmWithContext(ctx, exchange, "", true, false, amqp.Publishing{Body: probe, DeliveryMode: amqp.Persistent}))
		require(must(c.WaitContext(ctx)), "probe not confirmed")
	}
	publish()
	select {
	case r, ok := <-returned:
		require(ok && r.ReplyCode == amqp.NoRoute && r.Exchange == exchange && bytes.Equal(r.Body, probe), "unexpected return")
	case <-ctx.Done():
		panic("missing binding was not detected")
	}
	state := flow.state[2]
	refused := must(flow.decide.Call(ctx, 2, state, 1, 0))
	require(len(refused) == 1 && refused[0] == state, "unhealthy launch advanced isolation state")
	log.Print("readiness: confirmed unroutable probe, launch refused")
	check(ch.QueueBind(queue, "", exchange, false, nil))
	publish()
	d := fetch(ctx, ch, queue)
	require(bytes.Equal(d.Body, probe), "missing projection route")
	check(d.Reject(false))
	dead := fetch(ctx, ch, queue+".dlq")
	require(bytes.Equal(dead.Body, probe) && dead.Headers["x-death"] != nil, "missing dead-letter route")
	check(dead.Ack(false))
	log.Print("readiness: projection and dead-letter routes verified")
}
