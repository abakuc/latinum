// Command ledger runs a bounded, synthetic, Unix-socket-only financial host.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abakuc/latinum/internal/batch"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

type scope struct {
	Ledger uint32 `json:"ledger"`
	Asset  string `json:"asset"`
	Scale  int    `json:"scale"`
}

type grant struct {
	Tenant   string `json:"tenant"`
	Register bool   `json:"register"`
	Transfer bool   `json:"transfer"`
	Scope    *scope `json:"-"`
}
type server struct {
	mu     sync.Mutex
	grants map[[32]byte]grant
	db     store
	engine engine
	access *authority
	// batches replaces the journal of single entries, db, if it is set.
	batches *service
}

func (s *server) grant(r *http.Request, token string, ok bool) (grant, bool) {
	if s.access != nil && ok {
		return s.access.check(r, token)
	}
	g, exists := s.grants[sha256.Sum256([]byte(token))]
	return g, exists
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, err error) {
	switch err {
	case conflict:
		respond(w, 409, "conflict")
	case mismatch:
		respond(w, 409, "mismatch")
	case refused:
		respond(w, 409, "refused")
	default:
		respond(w, 503, "unknown")
	}
}

// Every request field is a string except ledger. No client-supplied scope,
// duplicate keys, nulls, field aliases or additional JSON values.
func parse(r io.Reader) (entry, bool) {
	raw, err := io.ReadAll(io.LimitReader(r, 2049))
	if err != nil || len(raw) > 2048 {
		return entry{}, false
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return entry{}, false
	}
	var e entry
	fields := map[string]*string{"secondDebit": &e.SecondDebit, "secondCredit": &e.SecondCredit, "secondAmount": &e.SecondAmount, "kind": &e.Kind, "requestId": &e.Request, "asset": &e.Asset, "account": &e.Account, "normal": &e.Normal, "debit": &e.Debit, "credit": &e.Credit, "amount": &e.Amount, "pendingId": &e.Pending}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return entry{}, false
		}
		if k == "ledger" && e.Ledger == 0 {
			if d.Decode(&e.Ledger) != nil || e.Ledger == 0 {
				return entry{}, false
			}
			continue
		}
		p := fields[k.(string)]
		if p == nil || *p != "" || d.Decode(p) != nil || *p == "" {
			return entry{}, false
		}
	}
	_, err = d.Token()
	return e, err == nil && d.Decode(new(any)) == io.EOF
}
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.batches != nil {
		s.batched(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	auth := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(auth, "Bearer ")
	g, exists := s.grant(r, token, ok)
	if !ok || !exists || len(r.Header.Values("Authorization")) != 1 {
		respond(w, 403, "denied")
		return
	}
	j := journal{g.Tenant, s.db}
	ctx := r.Context()
	if s.access != nil && r.Method == "GET" && r.URL.Path == "/ready" && r.URL.RawQuery == "" {
		s.ready(ctx, w, g)
		return
	}
	if r.Method == "POST" {
		e, ok := parse(r.Body)
		if !ok || r.URL.RawQuery != "" {
			respond(w, 400, "invalid")
			return
		}
		allowed := false
		switch r.URL.Path {
		case "/ledgers":
			allowed = g.Register && e.Kind == "ledger"
		case "/accounts":
			allowed = g.Register && e.Kind == "account"
		case "/transfers":
			allowed = g.Transfer && (e.Kind == "linked" || e.Kind == "transfer" || e.Kind == "reserve" || e.Kind == "post" || e.Kind == "partial" || e.Kind == "void")
		}
		if g.Scope != nil {
			allowed = allowed && e.Ledger == g.Scope.Ledger
			if e.Kind == "ledger" {
				allowed = allowed && e.Asset == g.Scope.Asset
			} else if allowed {
				rows, err := j.load(ctx)
				if err != nil && (len(rows) == 0 || rows[len(rows)-1].entry != e) {
					fail(w, err)
					return
				}
				allowed = false
				for _, row := range rows {
					if row.Kind == "ledger" && row.Ledger == e.Ledger && row.Asset == g.Scope.Asset {
						allowed = true
					}
				}
			}
		}
		if !allowed {
			respond(w, 403, "denied")
			return
		}
		if s.access != nil {
			if err := s.access.permit(ctx, j, token, e); err != nil {
				if err == denied {
					respond(w, 403, "denied")
				} else {
					fail(w, err)
				}
				return
			}
		}
		if err := j.apply(ctx, s.engine, e); err != nil {
			fail(w, err)
			return
		}
		// A partial capture can be committed even when its reply is lost.
		// Report success only after a stable read of both sides, including
		// on exact retry. Never invite a replacement instruction.
		if e.Kind == "partial" {
			rows, err := j.load(ctx)
			if err == nil {
				_, err = j.inspect(ctx, s.engine, e.Ledger, rows)
			}
			if err != nil {
				fail(w, unknown)
				return
			}
		}
		respond(w, 200, e)
		return
	}
	if r.Method != "GET" {
		respond(w, 405, "method")
		return
	}
	if c, ok := j.db.(*prefixStore); ok && r.URL.Path == "/reconciliation" {
		c.clear()
	}
	rows, err := j.load(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	type definition struct {
		ID    uint32 `json:"ledger"`
		Asset string `json:"asset"`
		Scale int    `json:"scale"`
	}
	ledgers := []definition{}
	var selected definition
	for _, v := range rows {
		if v.Kind == "ledger" {
			if g.Scope != nil && (v.Ledger != g.Scope.Ledger || v.Asset != g.Scope.Asset) {
				continue
			}
			l := definition{v.Ledger, v.Asset, 7}
			ledgers = append(ledgers, l)
			if (r.URL.Path == "/statements" || r.URL.Path == "/refusals") && r.URL.Query().Get("ledger") == strconv.FormatUint(uint64(l.ID), 10) {
				statement(w, r, rows, l.ID)
				return
			}
			if r.URL.RawQuery == "ledger="+strconv.FormatUint(uint64(l.ID), 10) {
				selected = l
			}
		}
	}
	if r.URL.Path == "/ledgers" && r.URL.RawQuery == "" {
		respond(w, 200, ledgers)
		return
	}
	if selected.ID == 0 || (r.URL.Path != "/accounts" && r.URL.Path != "/reconciliation") {
		respond(w, 404, "absent")
		return
	}
	result, err := j.inspect(ctx, s.engine, selected.ID, rows)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, map[string]any{"status": "matched", "definition": selected, "accounts": result})
}

func run() error {
	if len(os.Args) == 3 && os.Args[1] == "--consumer" {
		return consumer(os.Args[2])
	}
	if len(os.Args) != 3 {
		return errors.New("usage: ledger PRIVATE_DIRECTORY REPLICA_PORT")
	}
	dir := os.Args[1]
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0700 {
		return errors.New("private directory required")
	}
	port, err := strconv.ParseUint(os.Args[2], 10, 16)
	if err != nil || port == 0 {
		return errors.New("invalid port")
	}
	s := &server{grants: make(map[[32]byte]grant), db: profile{}}
	data, err := os.ReadFile(filepath.Join(dir, "access.json"))
	if err != nil {
		return err
	}
	if err = s.loadGrants(data); err != nil {
		return err
	}
	db, err := tb.NewClient(tb.ToUint128(7001), "127.0.0.1:"+strconv.Itoa(int(port)))
	if err != nil {
		return err
	}
	defer db.Close()
	s.engine = db
	s.batches = batches(db, false)
	listener, err := net.Listen("unix", filepath.Join(dir, "ledger.sock"))
	if err != nil {
		return err
	}
	defer listener.Close()
	return (&http.Server{Handler: s, ReadTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 4096}).Serve(listener)
}

// batches selects the batch journal. Until the two are compared, the old one
// stays the default.
func batches(db tb.Client, hourly bool) *service {
	if os.Getenv("LATINUM_BATCHES") != "1" {
		return nil
	}
	return &service{store: batch.Remote{URL: "http://127.0.0.1:8888"}, engine: db, hourly: hourly}
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func (s *server) loadGrants(data []byte) error {
	var grants []struct {
		ScopeJSON json.RawMessage `json:"scope"`
		Token     string          `json:"token"`
		grant
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&grants) != nil || decoder.Decode(new(any)) != io.EOF || len(grants) == 0 {
		return errors.New("invalid access")
	}
	for _, g := range grants {
		h := sha256.Sum256([]byte(g.Token))
		if len(g.ScopeJSON) != 0 {
			var p scope
			d := json.NewDecoder(strings.NewReader(string(g.ScopeJSON)))
			d.DisallowUnknownFields()
			if d.Decode(&p) != nil || p.Ledger < 65536 || !unit.MatchString(p.Asset) || p.Scale != 7 {
				return errors.New("invalid ledger scope")
			}
			g.Scope = &p
		}
		if _, ok := s.grants[h]; ok || len(g.Token) < 32 || !name.MatchString(g.Token) || !name.MatchString(g.Tenant) {
			return errors.New("invalid grant")
		}
		s.grants[h] = g.grant
	}
	return nil
}
