package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/abakuc/katra"
	"github.com/abakuc/latinum/internal/batch"
	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

var client = &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *server) ready(ctx context.Context, w http.ResponseWriter, g grant) {
	capabilities := []string{"register", "transfer", "reserve", "post", "partial", "void", "reconcile", "linked", "statements", "never-minus", "batches", "settled-at", "statement-positions"}
	_, err := s.batches.engine.QueryAccounts(tb.QueryFilter{Limit: 1})
	if err != nil {
		fail(w, unknown)
		return
	}
	if _, err := s.batches.store.Get(ctx, batch.ReviewKey("ready")); err != nil {
		fail(w, unknown)
		return
	}
	conn, err := amqp.DialConfig("amqp://fixture:fixture@127.0.0.1:5672/", amqp.Config{Dial: amqp.DefaultDial(2 * time.Second)})
	if err != nil {
		fail(w, unknown)
		return
	}
	if conn.Close() != nil {
		fail(w, unknown)
		return
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:5556/.well-known/openid-configuration", nil)
	if err != nil {
		fail(w, unknown)
		return
	}
	res, err := client.Do(req)
	if err != nil {
		fail(w, unknown)
		return
	}
	defer res.Body.Close()
	var doc struct{ Issuer string }
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&doc) != nil || doc.Issuer != issuer {
		fail(w, unknown)
		return
	}
	respond(w, 200, map[string]any{"contract": "latinum.synthetic.v1", "tenant": g.Tenant, "profile": s.access.profile, "scale": 7, "synthetic": true, "ready": true, "dependencies": map[string]bool{"ledger": true, "broker": true, "store": true, "identity": true, "policy": true}, "capabilities": capabilities})
}
func consumer(dir string) error {
	p := os.Getenv("PROFILE")
	if p != "aws" && p != "cloudflare" && p != "gcp" {
		return unknown
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return unknown
	}
	wasm, err := os.ReadFile(filepath.Join(dir, "katra.wasm"))
	if err != nil {
		return err
	}
	auth, err := katra.New(context.Background(), wasm)
	if err != nil {
		return err
	}
	defer auth.Close(context.Background())
	db, err := tb.NewClient(tb.ToUint128(7001), "127.0.0.1:3001")
	if err != nil {
		return err
	}
	defer db.Close()
	a := &authority{dir: dir, profile: p, engine: auth}
	s := &server{access: a, batches: batches(db, true)}
	listener, err := net.Listen("unix", filepath.Join(dir, "api.sock"))
	if err != nil {
		return err
	}
	defer listener.Close()
	h := http.Server{Handler: s, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}, ReadTimeout: 10 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	return h.ServeTLS(listener, filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
}
