package latinum

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestConsumer(t *testing.T) {
	ready, err := os.ReadFile("../../../contracts/consumer/ready.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing credential")
		}
		if r.URL.Path == "/ready" {
			w.Write(ready)
			return
		}
		if r.URL.Path == "/accounts" && r.Method == "GET" {
			w.Write([]byte(`{"status":"matched","definition":{"ledger":80001,"asset":"GBP","scale":7},"accounts":[]}`))
			return
		}
		if r.URL.Path == "/statements" {
			if r.URL.RawQuery != "ledger=80001&offset=0&end=0" {
				t.Error(r.URL)
			}
			w.Write([]byte(`{"entries":[],"next":0,"end":0}`))
			return
		}
		var v Instruction
		if json.NewDecoder(r.Body).Decode(&v) != nil || r.Method != "POST" || r.URL.RawQuery != "" {
			t.Error("bad request")
		}
		if want := map[string]string{"ledger": "/ledgers", "account": "/accounts"}[v.Kind]; (want != "" && r.URL.Path != want) || (want == "" && r.URL.Path != "/transfers") {
			t.Error(r.URL)
		}
		switch v.Request {
		case "conflict", "mismatch":
			w.WriteHeader(409)
			json.NewEncoder(w).Encode(v.Request)
			return
		case "refused":
			w.WriteHeader(403)
			return
		case "lost":
			w.WriteHeader(503)
			return
		case "redirect":
			http.Redirect(w, r, "/ready", 307)
			return
		case "changed":
			v.Amount = "1"
		}
		json.NewEncoder(w).Encode(v)
	}))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	c, err := Connect(t.Context(), Config{srv.URL, srv.URL, "fixture-one", "aws", pool, func(context.Context) (string, error) { return "test", nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, kind := range []string{"ledger", "account", "transfer", "reserve", "post", "partial", "void", "linked"} {
		v := Instruction{Kind: kind, Request: "stable", Ledger: 80001}
		switch kind {
		case "linked":
			v.SecondAmount = "1"
			fallthrough
		case "transfer", "reserve", "partial":
			v.Amount = "9007199254740993"
		}
		if err := c.Submit(t.Context(), v); err != nil {
			t.Fatal(kind, err)
		}
	}
	v := Instruction{Kind: "transfer", Ledger: 80001, Amount: "9007199254740993"}
	for id, want := range map[string]error{"refused": ErrDenied, "lost": ErrUnknown, "conflict": ErrConflict, "mismatch": ErrMismatch, "redirect": ErrUnknown, "changed": ErrUnknown} {
		v.Request = id
		if err := c.Submit(t.Context(), v); !errors.Is(err, want) {
			t.Fatal(id, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(c.Submit(ctx, v), context.Canceled) {
		t.Fatal("cancel")
	}
	v.Amount = ".0001"
	if c.Submit(t.Context(), v) != ErrInvalid {
		t.Fatal("fraction")
	}
	if _, err = c.Accounts(t.Context(), 80001); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Statement(t.Context(), 80001, 0, 0); err != nil {
		t.Fatal(err)
	}
}
