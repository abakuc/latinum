package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLocalTargets(t *testing.T) {
	calls := 0
	fake := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{Request: r, StatusCode: 302, Header: http.Header{"Location": []string{"https://outside.invalid/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	c := *httpLocal
	c.Transport = localStore{fake}
	for _, target := range []string{"https://outside.invalid/ready", "http://127.0.0.1:4566/ready", storeOrigin + "/ready?next=external", storeOrigin + "/lookup", "http://user@127.0.0.1:8888/ready", storeOrigin + "/%72eady"} {
		if _, err := c.Get(target); !errors.Is(err, refusedTarget) {
			t.Fatal(target, err)
		}
	}
	if calls != 0 {
		t.Fatal("reached network transport", calls)
	}
	if _, err := c.Get(storeOrigin + "/ready"); !errors.Is(err, refusedTarget) || calls != 1 {
		t.Fatal("followed redirect", err, calls)
	}
}

func TestDialRefusesBeforeDNS(t *testing.T) {
	dial := exactDial("127.0.0.1:8888", func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected dial")
		return nil, nil
	})
	for _, target := range []string{"outside.invalid:8888", "localhost:8888", "127.0.0.1:4566", "[::1]:8888"} {
		if _, err := dial(context.Background(), "tcp", target); !errors.Is(err, refusedTarget) {
			t.Fatal(target, err)
		}
	}
	if _, err := dialBroker("amqp://outside.invalid/"); !errors.Is(err, refusedTarget) {
		t.Fatal(err)
	}
}
