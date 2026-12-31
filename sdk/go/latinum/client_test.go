package latinum

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestConsumer(t *testing.T) {
	refusals := `{"entries":[{"kind":"transfer","requestId":"R","ledger":80001,"debit":"b","credit":"a","amount":"9","codes":["exceeds_credits"]}],"next":1,"end":1}`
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
		if r.URL.Path == "/refusals" {
			w.Write([]byte(refusals))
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
		case "denied":
			w.WriteHeader(403)
			return
		case "refused":
			w.WriteHeader(409)
			w.Write([]byte("\"refused\"\n"))
			return
		case "other":
			w.WriteHeader(409)
			w.Write([]byte("\"something\"\n"))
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
	for id, want := range map[string]error{"denied": ErrDenied, "refused": ErrRefused, "other": ErrUnknown, "lost": ErrUnknown, "conflict": ErrConflict, "mismatch": ErrMismatch, "redirect": ErrUnknown, "changed": ErrUnknown} {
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
	got, err := c.Refusals(t.Context(), 80001, 0, 0)
	if err != nil || len(got.Entries) != 1 || got.Entries[0].Request != "R" || got.Entries[0].Codes[0] != "exceeds_credits" {
		t.Fatal(got, err)
	}
	for _, bad := range []string{
		strings.Replace(refusals, `["exceeds_credits"]`, "[]", 1), strings.Replace(refusals, "80001", "80002", 1),
		strings.Replace(refusals, `"next":1`, `"next":2`, 1), strings.Replace(refusals, `"codes"`, `"reason"`, 1),
	} {
		refusals = bad
		if _, err := c.Refusals(t.Context(), 80001, 0, 0); err != ErrUnknown {
			t.Fatal(bad, err)
		}
	}
	// A host without the rule stays usable, and a caller can insist on it.
	if err := c.Requires(t.Context(), "never-minus"); err != ErrUnavailable {
		t.Fatal(err)
	}
	ready = bytes.Replace(ready, []byte(`"reconcile"`), []byte(`"reconcile","never-minus"`), 1)
	if err := c.Requires(t.Context(), "never-minus"); err != nil {
		t.Fatal(err)
	}
}
