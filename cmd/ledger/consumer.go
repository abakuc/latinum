package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abakuc/katra"
	amqp "github.com/rabbitmq/amqp091-go"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// Only positive, immutable provider reads can be reused under the writer lock.
// Missing records, errors and incomplete admissions always go to the provider.
type prefixStore struct {
	store
	mu    sync.Mutex
	cache map[string]string
}

func (s *prefixStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache = map[string]string{}
}
func (s *prefixStore) remembered(k string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache[k]
}
func (s *prefixStore) call(ctx context.Context, path string, args ...string) (string, error) {
	if path == "lookup" {
		if v := s.remembered(args[0]); v != "" {
			return v, nil
		}
	}
	v, err := s.store.call(ctx, path, args...)
	if err == nil && path == "lookup" && v != "" {
		s.mu.Lock()
		s.cache[args[0]] = v
		s.mu.Unlock()
	}
	return v, err
}

// refusedEntry adds the engine's codes to an instruction without effect.
type refusedEntry struct {
	entry
	Codes []string `json:"codes"`
}

// statement lists instructions with an effect at /statements and definite
// refusals at /refusals. Both only ever grow at the end.
func statement(w http.ResponseWriter, r *http.Request, rows []record, id uint32) {
	if r.URL.ForceQuery || r.URL.RawPath != "" {
		respond(w, 400, "invalid")
		return
	}
	q := r.URL.Query()
	start, e1 := strconv.Atoi(q.Get("offset"))
	end, e2 := strconv.Atoi(q.Get("end"))
	all := []any{}
	for _, row := range rows {
		if row.Ledger != id || (row.codes != "") != (r.URL.Path == "/refusals") {
			continue
		}
		if row.codes != "" {
			all = append(all, refusedEntry{row.entry, strings.Split(row.codes, ",")})
		} else {
			all = append(all, row.entry)
		}
	}
	if e1 != nil || e2 != nil || start < 0 || start > end || end > len(all) || r.URL.RawQuery != fmt.Sprintf("ledger=%d&offset=%d&end=%d", id, start, end) {
		respond(w, 400, "invalid")
		return
	}
	if end == 0 {
		end = len(all)
	}
	next := min(start+64, end)
	respond(w, 200, map[string]any{"next": next, "end": end, "entries": all[start:next]})
}
func (s *server) ready(ctx context.Context, w http.ResponseWriter, g grant) {
	capabilities := []string{"register", "transfer", "reserve", "post", "partial", "void", "reconcile", "linked", "statements", "never-minus"}
	if s.batches != nil {
		capabilities = append(capabilities, "batches", "settled-at", "statement-positions")
	} else {
		w.Header().Set("X-Latinum-Journal-Capacity", strconv.Itoa(capacity))
	}
	_, err := s.engine.QueryAccounts(tb.QueryFilter{Limit: 1})
	if err != nil {
		fail(w, unknown)
		return
	}
	if _, err := (profile{}).call(ctx, "lookup", key("slot", g.Tenant, 0), ""); err != nil {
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
	cache := &prefixStore{store: profile{}}
	cache.clear()
	a := &authority{dir: dir, profile: p, engine: auth}
	s := &server{db: cache, engine: db, access: a, batches: batches(db, true)}
	listener, err := net.Listen("unix", filepath.Join(dir, "api.sock"))
	if err != nil {
		return err
	}
	defer listener.Close()
	h := http.Server{Handler: s, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}, ReadTimeout: 10 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	return h.ServeTLS(listener, filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
}
