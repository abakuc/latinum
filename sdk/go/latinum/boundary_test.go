package latinum_test

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	l "github.com/abakuc/latinum/sdk/go/latinum"
)

// The relay uses only the public client. It replaces a successful acknowledgement
// with a gateway error. Never route production credentials through this fixture.
func lostAck(t *testing.T, client *l.Client, pay l.Instruction) {
	t.Helper()
	ctx := t.Context()
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" && r.Method == "GET" && client.Ready(ctx) == nil {
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(l.Readiness{Contract: "latinum.synthetic.v1", Tenant: "synthetic-1", Profile: os.Getenv("PROFILE"), Synthetic: true, Ready: true, Scale: 7, Capabilities: []string{"register", "transfer", "reserve", "post", "partial", "void", "reconcile"}, Dependencies: map[string]bool{"identity": true, "policy": true, "ledger": true, "broker": true, "store": true}})
			return
		}
		var v l.Instruction
		if r.Method != "POST" || r.URL.Path != "/transfers" || json.NewDecoder(r.Body).Decode(&v) != nil || v != pay || client.Submit(ctx, v) != nil {
			t.Error("relay did not observe acceptance")
		}
		w.WriteHeader(502)
	}))
	defer relay.Close()
	pool := x509.NewCertPool()
	pool.AddCert(relay.Certificate())
	via, err := l.Connect(ctx, l.Config{URL: relay.URL, AllowedOrigin: relay.URL, Tenant: "synthetic-1", Profile: os.Getenv("PROFILE"), RootCAs: pool, Token: func(context.Context) (string, error) { return "fixture", nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer via.Close()
	if !errors.Is(via.Submit(ctx, pay), l.ErrUnknown) {
		t.Fatal("lost reply classified as failure")
	}
	got, err := client.Reconcile(ctx, pay.Ledger)
	if err != nil || len(got.Accounts) != 2 || got.Accounts[0].DebitsPosted != pay.Amount {
		t.Fatal("missing posting", err)
	}
	if err := client.Submit(ctx, pay); err != nil {
		t.Fatal(err)
	}
}

// Act as a trusted synthetic verifier at the documented file boundary. This
// compares admission after step-up, without claiming a hardware ceremony.
func reviewBoundary(t *testing.T, dir string, c *l.Client, pay l.Instruction) {
	t.Helper()
	ctx := t.Context()
	pay.Request = "reviewed"
	body, err := json.Marshal(pay)
	if err != nil {
		t.Fatal(err)
	}
	op := fmt.Sprintf("%x", sha256.Sum256(append([]byte("synthetic-1/"), body...)))
	now := time.Now().UnixMilli()
	publish := func(subject, limit, revision string, active bool) {
		data := map[string]any{"generation": 1, "revision": revision, "limit": limit, "dual": true,
			"sessions": map[string]any{subject: map[string]any{"subject": subject, "issuer": "http://127.0.0.1:5556", "audience": "latinum", "tenant": "synthetic-1", "role": "review", "id": "session-" + subject, "generation": 1, "issued": now - 1000, "expires": now + 60000, "active": active}},
			"reviews":  map[string]any{op: map[string]any{"reviewer": subject, "id": "proof-" + subject, "operation": op, "revision": "dual", "at": now}}}
		file := filepath.Join(dir, "policy.json")
		raw, err := json.Marshal(data)
		if err != nil || os.WriteFile(file+"-test", raw, 0600) != nil || os.Rename(file+"-test", file) != nil {
			t.Fatal("cannot publish test policy")
		}
	}
	for _, control := range []struct {
		limit, revision string
		active          bool
	}{{"1000", "dual", false}, {"1000", "changed", true}, {"525", "dual", true}} {
		publish("reviewer-a", control.limit, control.revision, control.active)
		if !errors.Is(c.Submit(ctx, pay), l.ErrDenied) {
			t.Fatal("control accepted", control)
		}
	}
	// Replace the approval while callers submit the same instruction. Either
	// current reviewer may authorise the terms, but there must be only one effect.
	var wg sync.WaitGroup
	for _, subject := range []string{"reviewer-a", "reviewer-b"} {
		publish(subject, "1000", "dual", true)
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := c.Submit(ctx, pay); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	wg.Wait()
	got, err := c.Reconcile(ctx, pay.Ledger)
	if err != nil || len(got.Accounts) != 2 || got.Accounts[0].DebitsPosted != "532" || got.Accounts[1].CreditsPosted != "532" {
		t.Fatal("review race", got, err)
	}
	publish("reviewer-b", "1000", "dual", false)
	if !errors.Is(c.Submit(ctx, pay), l.ErrDenied) {
		t.Fatal("revoked approval remained usable")
	}
	t.Log("current review, policy revision, rolling limit and concurrent retries confirmed against one additional posting")
}
