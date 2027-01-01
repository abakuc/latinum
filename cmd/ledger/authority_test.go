package main

import (
	"encoding/json"
	"github.com/abakuc/katra"
	"github.com/abakuc/latinum/internal/batch/doubles"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCurrentAuthority(t *testing.T) {
	file := os.Getenv("KATRA_WASM")
	if file == "" {
		t.Skip("requires pinned Katra")
	}
	wasm, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := katra.New(t.Context(), wasm)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close(t.Context())
	t.Run("entries", func(t *testing.T) {
		f := &fake{}
		s := host(&memory{data: map[string]string{}}, f)
		currentAuthority(t, engine, s, func(a *authority) { s.access = a }, func() int { return len(f.transfers) })
	})
	t.Run("batches", func(t *testing.T) {
		f := doubles.NewEngine()
		s := batchHost(t, doubles.NewStore(), f)
		s.batches.hourly = true
		currentAuthority(t, engine, s, func(a *authority) { s.access = a }, func() int { return len(f.Transfers) })
	})
}

func currentAuthority(t *testing.T, engine *katra.Engine, s http.Handler, access func(*authority), effects func() int) {
	a := &authority{dir: t.TempDir(), engine: engine}
	access(a)
	token := strings.Repeat("a", 32)
	now := uint64(time.Now().UnixMilli())
	maker := session{"alice", issuer, "latinum", "alpha", "operations", "session", 1, now - 1000, now + 60000, true}
	reviewer := maker
	reviewer.Subject = "bob"
	reviewer.ID = "other"
	reviewer.Role = "review"
	dual := true
	d := directory{Generation: 1, Limit: "10000000000000000", Revision: "r1", Dual: &dual, Sessions: map[string]session{digest(token): maker, "reviewer": reviewer}, Reviews: map[string]approvalProof{}}
	save := func() {
		raw, e := json.Marshal(d)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(a.dir, "policy.json"), raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	save()
	call(t, s, token, "/ledgers", ledger, 200)
	call(t, s, token, "/accounts", first, 200)
	call(t, s, token, "/accounts", second, 200)
	refuse := func() { save(); call(t, s, token, "/transfers", send, 403) }
	refuse()
	v, _ := parse(strings.NewReader(send))
	op := digest("alpha/" + v.text())
	p := approvalProof{"reviewer", "proof", op, "r1", now}
	d.Reviews[op] = p
	for _, mutate := range []func(*session){
		func(s *session) { s.Subject = "alice" }, func(s *session) { s.Tenant = "beta" }, func(s *session) { s.Expires = now - 1 }, func(s *session) { s.Active = false }, func(s *session) { s.Audience = "other" }, func(s *session) { s.Generation++ }, func(s *session) { s.Issuer = "untrusted" },
	} {
		bad := reviewer
		mutate(&bad)
		d.Sessions["reviewer"] = bad
		refuse()
	}
	d.Sessions["reviewer"] = reviewer
	d.Revision = "r2"
	refuse()
	d.Revision = "r1"
	p.At = now - 60001
	d.Reviews[op] = p
	refuse()
	p.At = now
	d.Reviews[op] = p
	d.Limit = "1"
	refuse()
	d.Limit = "10000000000000000"
	save()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("POST", "/transfers", strings.NewReader(send))
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Errorf("status %d", w.Code)
			}
		}()
	}
	wg.Wait()
	if effects() != 1 {
		t.Fatal("duplicate or missing effect")
	}
	maker.Active = false
	d.Sessions[digest(token)] = maker
	refuse()
}
func TestRollingLimit(t *testing.T) {
	now := time.Now()
	v := entry{Ledger: 90001, Kind: "linked", Amount: "6", SecondAmount: "5"}
	prior := []record{{entry: v, stamp: uint64(now.Add(-time.Hour).UnixNano())}}
	if within(prior, v, now, "21") || !within(prior, v, now, "22") || !within(prior, v, now.Add(1), "11") {
		t.Fatal("limit boundary")
	}
}

func TestBridgeDoesNotOverrideRevocation(t *testing.T) {
	a := authority{dir: t.TempDir(), profile: "aws"}
	for file, body := range map[string]string{
		"policy.json":   `{"generation":2,"revision":"changed","dual":true,"limit":"9","revoked":{"alice":true}}`,
		"sessions.json": `{"prior":{"subject":"alice","active":true},"next":{"subject":"alice","active":true},"different":{"subject":"bob","active":true}}`,
	} {
		if err := os.WriteFile(filepath.Join(a.dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, ok := a.read()
	if !ok || d.Sessions["prior"].Active || d.Sessions["next"].Active || !d.Sessions["different"].Active || !*d.Dual || d.Generation != 2 {
		t.Fatal("policy lost on renewal")
	}
}
