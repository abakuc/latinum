package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/abakuc/latinum/approval"
	"github.com/abakuc/latinum/domains/catalogue"
	"github.com/abakuc/latinum/domains/installed"
	"github.com/abakuc/latinum/migration"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func file(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	must(t, e)
	return b
}
func encode(t *testing.T, v any) []byte { t.Helper(); b, e := json.Marshal(v); must(t, e); return b }
func setup(t *testing.T, name string) (host, control, []byte) {
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0700))
	archive := filepath.Join(dir, "archive")
	must(t, os.Mkdir(archive, 0700))
	d := file(t, "../../config.yml")
	must(t, os.WriteFile(filepath.Join(dir, "directory.yaml"), d, 0600))
	raw := file(t, "../../domains/"+name+"/example.yaml")
	scope := catalogue.Scope{Tenant: "north", Ledger: 101}
	s := catalogue.Session{Grant: catalogue.Access{Scope: scope, Manage: true, Read: true, Propose: true, PackageAllows: true}, Selection: catalogue.Selection{Binding: catalogue.Binding{Scope: scope, Name: name, Version: "1.0.0", Digest: catalogue.Digest(raw)}}}
	definition, err := catalogue.Parse(raw)
	must(t, err)
	rel := definition.Relationships[0]
	object := func(id, kind string) catalogue.Object {
		fields := map[string]string{}
		for key := range definition.Entities[kind].Fields {
			fields[key] = "hidden"
		}
		return catalogue.Object{Scope: scope, ID: id, Kind: kind, Fields: fields}
	}
	s.Objects = []catalogue.Object{object("a", rel.From), object("b", rel.To)}
	s.Edges = []catalogue.Edge{{From: "a", To: "b"}}
	c := control{Workspace: "north/gbp7", Person: "owner", TokenDigest: catalogue.Digest([]byte(strings.Repeat("k", 40))), DirectoryDigest: catalogue.Digest(d), Expires: time.Now().Unix() + 300, Session: s}
	return host{dir: dir, archive: catalogue.Archive{Directory: archive}}, c, raw
}
func (h *host) pinControl(t *testing.T, c control) {
	data := encode(t, c)
	must(t, os.WriteFile(filepath.Join(h.dir, "control.json"), data, 0600))
	h.pin = catalogue.Digest(data)
}
func (h *host) install(t *testing.T, c *control, raw []byte) {
	h.pinControl(t, *c)
	var result bytes.Buffer
	must(t, h.run("install", bytes.NewReader(raw), &result))
	must(t, json.Unmarshal(result.Bytes(), &c.Session))
	c.Person = "alice"
	h.pinControl(t, *c)
}

func TestInstalledHost(t *testing.T) {
	for _, pkg := range []string{"escrow", "marketplace"} {
		t.Run(pkg, func(t *testing.T) {
			h, c, raw := setup(t, pkg)
			h.install(t, &c, raw)
			get := func(format string, want int) string {
				t.Helper()
				req := httptest.NewRequest(http.MethodGet, "/domain", nil)
				req.Header.Set("Authorization", "Bearer "+strings.Repeat("k", 40))
				req.Header.Set("Accept", format)
				w := httptest.NewRecorder()
				h.archive.Handler(h.resolve).ServeHTTP(w, req)
				if w.Code != want || strings.Contains(w.Body.String(), "hidden") {
					t.Fatalf("response %d", w.Code)
				}
				return w.Body.String()
			}
			for _, tokens := range [][]string{nil, {"Bearer " + strings.Repeat("x", 40)}, {"Bearer " + strings.Repeat("k", 40), "Bearer " + strings.Repeat("k", 40)}} {
				req := httptest.NewRequest(http.MethodGet, "/domain", nil)
				for _, token := range tokens {
					req.Header.Add("Authorization", token)
				}
				w := httptest.NewRecorder()
				h.archive.Handler(h.resolve).ServeHTTP(w, req)
				if w.Code != 403 {
					t.Fatal("ambiguous or missing credential")
				}
			}
			for _, format := range []string{"application/json", "text/html", "text/plain"} {
				if !strings.Contains(get(format, 200), pkg) {
					t.Fatal("missing package")
				}
			}
			c.Person = "bob"
			h.pinControl(t, c)
			if strings.Contains(get("text/html", 200), "Account proposals") {
				t.Fatal("reviewer proposed")
			}
			for _, change := range []func(*control){
				func(c *control) { c.Person = "unknown" }, func(c *control) { c.TokenDigest = "" }, func(c *control) { c.Expires = 1 },
				func(c *control) { c.Workspace = "south/gbp7" }, func(c *control) { c.Workspace = "north/eur7" },
				func(c *control) { c.Session.Grant.PackageAllows = false }, func(c *control) { c.Session.Head.Digest = "bad" },
			} {
				trial := c
				change(&trial)
				h.pinControl(t, trial)
				get("text/plain", 403)
			}
			c.Person = "alice"
			h.pinControl(t, c)
			s, e := h.load()
			must(t, e)
			testBusiness(t, h, s.Session)
			stale := h
			c.Person = "owner"
			h.pinControl(t, c)
			var result bytes.Buffer
			must(t, h.run("remove", nil, &result))
			must(t, json.Unmarshal(result.Bytes(), &c.Session.Head))
			h.pinControl(t, c)
			get("text/html", 403)
			if _, err := stale.load(); err == nil {
				t.Fatal("stale host")
			}
			result.Reset()
			must(t, h.run("export", nil, &result))
			if !bytes.Equal(raw, result.Bytes()) {
				t.Fatal("lost history")
			}
		})
	}
}

func testBusiness(t *testing.T, h host, s catalogue.Session) {
	scope := s.Grant.Scope
	b := &migration.Business{Version: "v1", Labels: map[string]string{"a": "Parent", "b": "Child"}, Bindings: map[string]string{"buyer": "b"}, Edges: []migration.Edge{{From: "a", To: "b"}}}
	in := migration.Input{Snapshot: migration.Snapshot{Tenant: scope.Tenant, Scale: 7, Count: 1, Accounts: []migration.Account{{ID: "buyer", Asset: "GBP"}, {ID: "shop", Asset: "GBP"}}, Events: []migration.Event{{Sequence: 1, ID: "one", Kind: "transfer", Debit: "buyer", Credit: "shop", Asset: "GBP", Amount: "1"}}}, Financial: migration.Financial{Version: "v1", Accounts: map[string]string{"buyer": "buyer", "shop": "shop"}}, Business: b}
	pins := migration.Pin(in.Snapshot, in.Financial, b)
	rows := migration.Compare(t.Context(), pins, in.Snapshot, in.Financial, nil, nil, nil).Projection
	compare := func(want string) {
		t.Helper()
		pins = migration.Pin(in.Snapshot, in.Financial, b)
		result, e := installed.Compare(t.Context(), h.archive, s, scope, pins, in, &rows, b)
		if e != nil || result.Report.Financial != "matched" || result.Report.Business != want || !reflect.DeepEqual(rows, result.Report.Projection) {
			t.Fatal(result, e)
		}
	}
	compare("matched")
	b.Edges = nil
	compare("blocked")
	third := s.Objects[0]
	third.ID = "c"
	s.Objects = append(s.Objects, third)
	s.Edges = append(s.Edges, catalogue.Edge{From: "c", To: "b"})
	b.Edges = []migration.Edge{{From: "a", To: "b"}, {From: "c", To: "b"}}
	b.Labels["c"] = "Another parent"
	compare("blocked")
}

// The host checks catalogue context separately from Cedar and Wasm approval.
// The only financial state in this comparison is an in-memory synthetic copy.
func TestInstalledApproval(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("build decisions first")
	}
	for _, pkg := range []string{"escrow", "marketplace"} {
		t.Run(pkg, func(t *testing.T) {
			h, c, raw := setup(t, pkg)
			h.install(t, &c, raw)
			d, e := approval.ParseDirectory(file(t, filepath.Join(h.dir, "directory.yaml")))
			must(t, e)
			engine, e := approval.NewWithDirectory(t.Context(), file(t, path), d)
			must(t, e)
			defer engine.Close(t.Context())
			state, e := approval.Initial(c.Workspace)
			must(t, e)
			now := int64(1000)
			apply := func(person string, cmd approval.Command) {
				t.Helper()
				now++
				var proof approval.Evidence
				if cmd.Action == "test" {
					proof = approval.Evidence{Provider: "passkey", Draft: cmd.Draft, People: []string{"alice", "bob", "carol"}}
				}
				actor := approval.Actor{Scope: c.Workspace, Person: person, Generation: state.Generation}
				next, e := engine.Transition(t.Context(), state, actor, cmd, now, proof)
				must(t, e)
				state = next
			}
			apply("owner", approval.Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury"})
			apply("owner", approval.Command{Action: "test", Draft: state.Draft.ID})
			apply("deputy", approval.Command{Action: "activate", Draft: state.Draft.ID})
			var pending catalogue.VoteReference
			var instruction []byte
			for i, id := range []string{"first", "second"} {
				apply("alice", approval.Command{Action: "submit", ID: id, Payee: "Merchant", Amount: "7"})
				instruction = []byte(state.Items[i].Seal)
				pending = catalogue.VoteReference{Selection: c.Session.Selection, Instruction: catalogue.Digest(instruction)}
				session, e := h.load()
				must(t, e)
				if !installed.Current(h.archive, session.Session, pending, instruction) {
					t.Fatal("fresh vote")
				}
				if i == 0 {
					apply("bob", approval.Command{Action: "approve", ID: id, Seal: string(instruction)})
				}
			}
			saved := encode(t, state)
			c.Person = "owner"
			c.Session.Selection.Generation = 0
			c.Session.Selection.Version = "1.1.0"
			newer := bytes.Replace(raw, []byte("1.0.0"), []byte("1.1.0"), 1)
			c.Session.Selection.Digest = catalogue.Digest(newer)
			h.install(t, &c, newer)
			check := func() {
				session, e := h.load()
				must(t, e)
				if installed.Current(h.archive, session.Session, pending, instruction) {
					t.Fatal("stale vote")
				}
				var recovered approval.State
				must(t, json.Unmarshal(saved, &recovered))
				rows, e := engine.Released(t.Context(), recovered)
				must(t, e)
				if len(rows) != 1 || rows[0].ID != "first" || !bytes.Equal(saved, encode(t, recovered)) {
					t.Fatal("release history changed")
				}
			}
			check()
			c.Person = "owner"
			h.pinControl(t, c)
			c.Session.Head, e = h.archive.Remove(c.Session.Head, c.Session.Grant, c.Session.Selection)
			must(t, e)
			c.Session.Selection = pending.Selection
			h.pinControl(t, c)
			var history bytes.Buffer
			must(t, h.run("export", nil, &history))
			if !bytes.Equal(raw, history.Bytes()) {
				t.Fatal("recovery used wrong resolver")
			}
			c.Person = "alice"
			h.pinControl(t, c)
			check()
			must(t, os.Remove(filepath.Join(h.archive.Directory, "0001.entry")))
			check()
		})
	}
}
