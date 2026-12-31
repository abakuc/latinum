package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// A two-book test double for the existing headless HTTP handler.
type twoBooks struct{ fake }

func (f *twoBooks) QueryAccounts(q tb.QueryFilter) (out []tb.Account, err error) {
	for _, a := range f.accounts {
		if a.Ledger == q.Ledger {
			out = append(out, a)
		}
	}
	return
}
func (f *twoBooks) QueryTransfers(q tb.QueryFilter) (out []tb.Transfer, err error) {
	for _, a := range f.transfers {
		if a.Ledger == q.Ledger {
			out = append(out, a)
		}
	}
	return
}
func (f *twoBooks) CreateTransfers(rows []tb.Transfer) ([]tb.CreateTransferResult, error) {
	r := rows[0]
	for i, a := range f.accounts {
		if a.ID == r.DebitAccountID {
			f.accounts[i].DebitsPosted = r.Amount
		}
		if a.ID == r.CreditAccountID {
			f.accounts[i].CreditsPosted = r.Amount
		}
	}
	return f.fake.CreateTransfers(rows)
}
func TestScopedRegistration(t *testing.T) {
	s := host(&memory{data: map[string]string{}}, new(twoBooks))
	token := sha256.Sum256([]byte("meter"))
	s.grants[token] = grant{"alpha", true, true, &scope{80001, "KWH", 7}}
	call(t, s, "meter", "/ledgers", ledger, 403)
	call(t, s, "admin", "/ledgers", ledger, 200)
	call(t, s, "meter", "/accounts", first, 403)
	call(t, s, "meter", "/transfers", send, 403)
	call(t, s, "meter", check, "", 404)
	if call(t, s, "meter", "/ledgers", "", 200) != "[]\n" {
		t.Fatal("foreign definition visible")
	}
}
func TestEV01ProcessRecovery(t *testing.T) {
	binary := os.Getenv("EV01_BINARY")
	if binary == "" {
		t.Skip("use make verify-energy for the separate client process")
	}
	raw, err := os.ReadFile(os.Getenv("EV01_TRACE"))
	if err != nil {
		t.Fatal(err)
	}
	exerciseEV01(t, binary, raw, 2)
	if os.Getenv("LATINUM_NEUTRAL_PROFILE") != "1" {
		exerciseEV01(t, binary, raw, 1)
	}
}
func exerciseEV01(t *testing.T, binary string, raw []byte, drop int32) {
	t.Helper()
	var err error
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := &server{db: &memory{data: map[string]string{}}, engine: new(twoBooks), grants: map[[32]byte]grant{}}
	if os.Getenv("LATINUM_NEUTRAL_PROFILE") == "1" {
		db, _ := replica(t)
		defer db.Close()
		s.db = profile{}
		s.engine = db
	}
	var access []map[string]any
	for i, asset := range []string{"KWH", "GBP"} {
		token := strings.Repeat(asset, 12)
		p := &scope{uint32(81001 + i), asset, 7}

		access = append(access, map[string]any{"tenant": "ev01", "token": token, "scope": p, "register": true, "transfer": true})
	}
	data, _ := json.Marshal(access)
	if err = s.loadGrants(data); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "access.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "ledger.sock"))
	if err != nil {
		t.Fatal(err)
	}
	var sends atomic.Int32
	var unavailable, corrupt, pending, extra atomic.Bool
	h := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unavailable.Load() && r.URL.Path == "/statements" {
			http.Error(w, "unknown", 503)
			return
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, r)
		if r.URL.Path == "/transfers" && sends.Add(1) == drop && rec.Code == 200 {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		response := rec.Body.Bytes()
		if corrupt.Load() {
			response = bytes.ReplaceAll(response, []byte("23100000"), []byte("23100001"))
		}
		if pending.Load() {
			response = bytes.ReplaceAll(response, []byte(`"creditsPending":"0"`), []byte(`"creditsPending":"1"`))
		}
		if extra.Load() {
			response = bytes.ReplaceAll(response, []byte(`"end":4`), []byte(`"end":5`))
		}
		w.WriteHeader(rec.Code)
		w.Write(response)
	})}
	go h.Serve(l)
	defer h.Close()
	run := func(want string, success bool) {
		t.Helper()
		cmd := exec.Command(binary, dir)
		cmd.Stdin = bytes.NewReader(raw)
		out, err := cmd.CombinedOutput()
		if (err == nil) != success || !strings.Contains(string(out), want) {
			t.Fatalf("%s: %v %s", want, err, out)
		}
	}
	if drop == 1 {
		run("KWH outcome unknown", false)
	} else {
		run("GBP outcome unknown", false)
	}
	unavailable.Store(true)
	run("unresolved", false)
	unavailable.Store(false)
	if drop == 1 {
		run("EV-01 reconciled", true)
	}
	corrupt.Store(true)
	run("discrepancy", false)
	corrupt.Store(false)
	pending.Store(true)
	run("discrepancy", false)
	pending.Store(false)
	extra.Store(true)
	run("discrepancy", false)
	extra.Store(false)
	run("EV-01 reconciled", true)
	run("EV-01 reconciled", true)
	if sends.Load() != 2 {
		t.Fatalf("%d sends", sends.Load())
	}
}

func TestInvalidScope(t *testing.T) {
	for _, p := range []string{"null", "{}", `{"ledger":81001,"asset":"KWH","scale":0}`, `{"ledger":81001,"asset":"KWH","scale":7,"other":true}`} {
		s := &server{grants: map[[32]byte]grant{}}
		if s.loadGrants([]byte(`[{"tenant":"ev01","token":"`+strings.Repeat("z", 40)+`","scope":`+p+`}]`)) == nil {
			t.Fatal("accepted", p)
		}
	}
}
