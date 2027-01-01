package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abakuc/katra"
	"github.com/abakuc/latinum/internal/batch"
)

// service answers from the batch journal. Each customer has its own queue, so
// one never waits for another. See specs/scale.
type service struct {
	store  batch.Store
	engine interface {
		batch.Engine
		batch.History
	}
	hourly    bool
	every     time.Duration // between full checks, or 0 for only on request
	mu        sync.Mutex
	customers map[string]*customer
	ctx       context.Context
	stop      context.CancelFunc
}

// life ends when the service closes.
func (s *service) life() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.begin()
}

func (s *service) begin() context.Context {
	if s.ctx == nil {
		s.ctx, s.stop = context.WithCancel(context.Background())
	}
	return s.ctx
}

type customer struct {
	batch.View
	queue   *batch.Queue
	sealer  *batch.Sealer
	checks  checks
	mu      sync.Mutex
	checked bool
	assets  map[uint32]string
}

func (s *service) customer(ctx context.Context, tenant string) (*customer, error) {
	s.mu.Lock()
	if s.customers == nil {
		s.customers = map[string]*customer{}
	}
	c := s.customers[tenant]
	if c == nil {
		sealer := &batch.Sealer{Tenant: tenant, Store: s.store, Engine: s.engine, Stopped: func(error) {
			log.Print("the books of one customer differ from the engine, and its payments are stopped")
		}}
		c = &customer{
			View:   batch.View{Tenant: tenant, Store: s.store, Engine: s.engine},
			queue:  batch.NewQueue(&batch.Writer{Tenant: tenant, Store: s.store, Engine: s.engine, Hourly: s.hourly}, sealer),
			sealer: sealer,
			assets: map[uint32]string{},
		}
		s.customers[tenant] = c
		if s.every > 0 {
			life := s.begin()
			c.checks.work.Go(func() { c.schedule(life, s.every) })
		}
	}
	s.mu.Unlock()
	c.mu.Lock()
	checked := c.checked
	c.mu.Unlock()
	if !checked {
		if err := c.Check(ctx); err != nil {
			return nil, unknown
		}
		c.mu.Lock()
		c.checked = true
		c.mu.Unlock()
	}
	return c, nil
}

func (s *service) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.begin()
	s.stop()
	for _, c := range s.customers {
		c.queue.Close()
		c.checks.work.Wait()
	}
}

// asset returns the asset of a ledger, or nothing if the customer has no such
// ledger. A definition never changes.
func (c *customer) asset(ctx context.Context, id uint32) (string, error) {
	c.mu.Lock()
	asset := c.assets[id]
	c.mu.Unlock()
	if asset != "" {
		return asset, nil
	}
	e, ok, err := c.Ledger(ctx, id)
	if err != nil {
		return "", unknown
	}
	if ok {
		c.mu.Lock()
		c.assets[id] = e.Asset
		c.mu.Unlock()
	}
	return e.Asset, nil
}

// instruction reads one object. Every field is a string except ledger. No
// duplicate keys, nulls, empty values or unknown fields.
func instruction(d *json.Decoder) (batch.Instruction, bool) {
	var e batch.Instruction
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return e, false
	}
	fields := map[string]*string{"secondDebit": &e.SecondDebit, "secondCredit": &e.SecondCredit, "secondAmount": &e.SecondAmount, "kind": &e.Kind, "requestId": &e.Request, "asset": &e.Asset, "account": &e.Account, "normal": &e.Normal, "debit": &e.Debit, "credit": &e.Credit, "amount": &e.Amount, "pendingId": &e.Pending, "settledAt": &e.SettledAt}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return e, false
		}
		if k == "ledger" && e.Ledger == 0 {
			if d.Decode(&e.Ledger) != nil || e.Ledger == 0 {
				return e, false
			}
			continue
		}
		p := fields[k.(string)]
		if p == nil || *p != "" || d.Decode(p) != nil || *p == "" {
			return e, false
		}
	}
	_, err := d.Token()
	return e, err == nil
}

// entries reads one instruction, or for /batches an object with a list.
func entries(r io.Reader, many bool) ([]batch.Instruction, bool) {
	limit := int64(2048)
	if many {
		limit = 2 * batch.MaxBytes
	}
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, false
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	var out []batch.Instruction
	if many {
		for _, want := range []json.Token{json.Delim('{'), "entries", json.Delim('[')} {
			if t, err := d.Token(); err != nil || t != want {
				return nil, false
			}
		}
	}
	for {
		if many && !d.More() {
			break
		}
		e, ok := instruction(d)
		if !ok || len(out) == batch.MaxInstructions {
			return nil, false
		}
		out = append(out, e)
		if !many {
			break
		}
	}
	if many {
		for _, want := range []json.Token{json.Delim(']'), json.Delim('}')} {
			if t, err := d.Token(); err != nil || t != want {
				return nil, false
			}
		}
	}
	return out, len(out) > 0 && d.Decode(new(any)) == io.EOF
}

func permitted(path string, g grant, kind string) bool {
	switch path {
	case "/ledgers":
		return g.Register && kind == "ledger"
	case "/accounts":
		return g.Register && kind == "account"
	case "/transfers", "/batches":
		return g.Transfer && kind != "ledger" && kind != "account"
	}
	return false
}

// submit is POST on one of the four paths.
func (s *server) submit(w http.ResponseWriter, r *http.Request, c *customer, g grant, token string) {
	ctx := r.Context()
	many := r.URL.Path == "/batches"
	list, ok := entries(r.Body, many)
	if !ok || r.URL.RawQuery != "" {
		respond(w, 400, "invalid")
		return
	}
	for _, e := range list {
		allowed := permitted(r.URL.Path, g, e.Kind)
		if allowed && g.Scope != nil {
			allowed = e.Ledger == g.Scope.Ledger
			asset := e.Asset
			if allowed && e.Kind != "ledger" {
				var err error
				if asset, err = c.asset(ctx, e.Ledger); err != nil {
					fail(w, unknown)
					return
				}
			}
			allowed = allowed && asset == g.Scope.Asset
		}
		if !allowed {
			respond(w, 403, "denied")
			return
		}
	}
	var guard batch.Guard
	if s.access != nil {
		guard = &gate{authority: s.access, token: token, tenant: g.Tenant, store: s.batches.store}
	}
	if many {
		type line struct {
			Request string   `json:"requestId"`
			Answer  string   `json:"answer"`
			Codes   []string `json:"codes,omitempty"`
		}
		answers := c.queue.Batch(ctx, list, guard)
		out := make([]line, len(list))
		for i, a := range answers {
			out[i] = line{list[i].Request, a.Outcome, a.Codes}
		}
		respond(w, 200, map[string]any{"answers": out})
		return
	}
	switch c.queue.One(ctx, list[0], guard).Outcome {
	case batch.Done:
		respond(w, 200, list[0])
	case batch.Refused:
		fail(w, refused)
	case batch.Conflict, batch.Invalid:
		fail(w, conflict)
	case batch.Denied:
		respond(w, 403, "denied")
	default:
		fail(w, unknown)
	}
}

// ServeHTTP answers one request. Reads use a fixed point and do not wait for
// the writer.
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	g, exists := s.grant(r, token, ok)
	if !ok || !exists || len(r.Header.Values("Authorization")) != 1 {
		respond(w, 403, "denied")
		return
	}
	ctx := r.Context()
	c, err := s.batches.customer(ctx, g.Tenant)
	if err != nil {
		fail(w, unknown)
		return
	}
	if s.access != nil && r.Method == "GET" && r.URL.Path == "/ready" && r.URL.RawQuery == "" {
		s.ready(ctx, w, g)
		return
	}
	if r.URL.Path == "/checks" && (r.Method == "POST" || r.Method == "GET") {
		s.full(w, r, c, g)
		return
	}
	if r.Method == "POST" {
		s.submit(w, r, c, g, token)
		return
	}
	if r.Method != "GET" {
		respond(w, 405, "method")
		return
	}
	type definition struct {
		ID    uint32 `json:"ledger"`
		Asset string `json:"asset"`
		Scale int    `json:"scale"`
	}
	if r.URL.Path == "/ledgers" && r.URL.RawQuery == "" {
		all, err := c.Ledgers(ctx)
		if err != nil {
			fail(w, unknown)
			return
		}
		out := []definition{}
		for _, e := range all {
			if g.Scope == nil || e.Ledger == g.Scope.Ledger && e.Asset == g.Scope.Asset {
				out = append(out, definition{e.Ledger, e.Asset, 7})
			}
		}
		respond(w, 200, out)
		return
	}
	id, err := strconv.ParseUint(r.URL.Query().Get("ledger"), 10, 32)
	asset := ""
	if err == nil && id != 0 && (g.Scope == nil || g.Scope.Ledger == uint32(id)) {
		if asset, err = c.asset(ctx, uint32(id)); err != nil {
			fail(w, unknown)
			return
		}
	}
	if asset == "" || g.Scope != nil && g.Scope.Asset != asset {
		respond(w, 404, "absent")
		return
	}
	switch r.URL.Path {
	case "/statements", "/refusals":
		s.list(w, r, c, uint32(id))
	case "/accounts", "/reconciliation":
		only := "ledger=" + strconv.FormatUint(id, 10)
		quick := r.URL.Path == "/reconciliation" && r.URL.RawQuery == only+"&since=seal"
		if r.URL.RawQuery != only && !quick {
			respond(w, 404, "absent")
			return
		}
		to, err := c.Point(ctx)
		if err != nil {
			fail(w, unknown)
			return
		}
		answer := map[string]any{"status": "matched", "definition": definition{uint32(id), asset, 7}}
		var accounts []batch.Totals
		if quick {
			var seal uint64
			var m batch.Mark
			if accounts, seal, err = c.Quick(ctx, uint32(id), to); err == nil {
				m, err = c.Checked(ctx)
			}
			// It never reads as a full result.
			answer["status"] = "matched since seal " + strconv.FormatUint(seal, 10)
			answer["seal"], answer["lastFull"] = seal, finished(m)
		} else {
			accounts, err = c.Reconcile(ctx, uint32(id), to)
		}
		if err == batch.ErrMismatch {
			err = mismatch
		} else if err != nil {
			err = unknown
		}
		if err != nil {
			fail(w, err)
			return
		}
		answer["accounts"] = accounts
		respond(w, 200, answer)
	default:
		respond(w, 404, "absent")
	}
}

// list has two forms. offset and end count the lines from the first, as before.
// batch, place and to continue from a position and show both times.
func (s *server) list(w http.ResponseWriter, r *http.Request, c *customer, id uint32) {
	ctx := r.Context()
	refusals := r.URL.Path == "/refusals"
	q := r.URL.Query()
	number := func(name string) uint64 {
		v, err := strconv.ParseUint(q.Get(name), 10, 48)
		if err != nil {
			return 1 << 63 // It never prints as it was sent.
		}
		return v
	}
	same := func(names ...string) bool {
		want := "ledger=" + strconv.FormatUint(uint64(id), 10)
		for _, n := range names {
			want += "&" + n + "=" + strconv.FormatUint(number(n), 10)
		}
		return want == r.URL.RawQuery && !r.URL.ForceQuery && r.URL.RawPath == ""
	}
	last, err := c.Point(ctx)
	if err != nil {
		fail(w, unknown)
		return
	}
	if q.Has("batch") {
		place, to := number("place"), number("to")
		if !same("batch", "place", "to") || to > last || place >= batch.MaxInstructions {
			respond(w, 400, "invalid")
			return
		}
		at := batch.Position{Batch: number("batch"), Place: int(place)}
		if to == 0 {
			to = last
		}
		if at.Batch > to+1 {
			respond(w, 400, "invalid")
			return
		}
		lines, next, err := c.Statement(ctx, id, at, to, refusals)
		if err != nil {
			fail(w, unknown)
			return
		}
		respond(w, 200, map[string]any{"entries": lines, "next": next, "to": to, "complete": next.Batch > to})
		return
	}
	start, end := number("offset"), number("end")
	if !same("offset", "end") || start > end && end != 0 {
		respond(w, 400, "invalid")
		return
	}
	out := []any{}
	count := uint64(0)
	for at := (batch.Position{Batch: 1}); at.Batch <= last; {
		lines, next, err := c.Statement(ctx, id, at, last, refusals)
		if err != nil {
			fail(w, unknown)
			return
		}
		for _, l := range lines {
			if count >= start && len(out) < 64 && (end == 0 || count < end) {
				if refusals {
					out = append(out, struct {
						batch.Instruction
						Codes []string `json:"codes"`
					}{l.Instruction, l.Codes})
				} else {
					out = append(out, l.Instruction)
				}
			}
			count++
		}
		at = next
	}
	if end == 0 && start == 0 {
		end = count
	}
	if start > end || end > count {
		respond(w, 400, "invalid")
		return
	}
	respond(w, 200, map[string]any{"next": start + uint64(len(out)), "end": end, "entries": out})
}

// gate applies the current policy to one request when its turn comes.
type gate struct {
	*authority
	token, tenant string
	store         batch.Store
	policy        directory
	session       session
	now           time.Time
}

func (g *gate) operation(e batch.Instruction) string { return digest(g.tenant + "/" + e.Text()) }

func (g *gate) Allow(ctx context.Context, e batch.Instruction) bool {
	d, ok := g.read()
	if !ok {
		return false
	}
	g.policy, g.session, g.now = d, d.Sessions[digest(g.token)], time.Now()
	return g.session.Tenant == g.tenant &&
		g.engine.Authorize(ctx, facts(d, g.session, "submit", g.operation(e), uint64(g.now.UnixMilli())), rolePolicy(g.session.Role), nil) == nil
}

func (g *gate) Limit() *big.Int {
	v, ok := new(big.Int).SetString(g.policy.Limit, 10)
	if !ok {
		return new(big.Int)
	}
	return v
}

func (g *gate) Reviews() bool { return *g.policy.Dual }

func (g *gate) Reviewed(ctx context.Context, e batch.Instruction, repeat bool) bool {
	d, op := g.policy, g.operation(e)
	p, ok := d.Reviews[op]
	reviewer := d.Sessions[p.Reviewer]
	if !ok || reviewer.Tenant != g.tenant || reviewer.Subject == g.session.Subject || p.Revision != d.Revision || p.Operation != op {
		return false
	}
	f := facts(d, reviewer, "approve", op, uint64(g.now.UnixMilli()))
	f.Proof = &katra.Proof{Binding: f.Expected, Session: reviewer.ID, Generation: reviewer.Generation, Request: f.Request, ID: p.ID, Verified: true, At: p.At}
	return g.engine.Authorize(ctx, f, rolePolicy(reviewer.Role), func(ctx context.Context, id string) (bool, error) {
		// An approval is used once. Only a repeat of the same instruction may
		// find it used.
		k := batch.ReviewKey(id)
		used, err := g.store.Get(ctx, k)
		if err != nil {
			return false, err
		}
		if used != "" {
			return used == op && repeat, nil
		}
		kept, err := g.store.Create(ctx, k, op)
		return kept == op, err
	}) == nil
}
