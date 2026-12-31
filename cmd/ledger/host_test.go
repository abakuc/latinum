package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tb "github.com/tigerbeetle/tigerbeetle-go"
)

type memory struct {
	data   map[string]string
	writes int
	lose   bool
}

func (m *memory) call(_ context.Context, path string, args ...string) (string, error) {
	if path == "lookup" {
		return m.data[args[0]], nil
	}
	m.writes++
	if prior := m.data[args[0]]; prior != "" {
		if prior == args[1] {
			return "duplicate", nil
		}
		return "conflict", nil
	}
	for _, k := range args[2:] {
		if m.data[k] != "" {
			return "conflict", nil
		}
	}
	if m.lose && strings.HasPrefix(args[0], "reg-done") {
		m.lose = false
		return "", unknown
	}
	for _, k := range append([]string{args[0]}, args[2:]...) {
		m.data[k] = args[1]
	}
	return "created", nil
}

type fake struct {
	snapshot
	writes            int
	missing, changing bool
}

func (f *fake) QueryAccounts(tb.QueryFilter) ([]tb.Account, error) {
	if f.missing {
		return nil, unknown
	}
	if f.changing {
		f.accounts[0].Timestamp++
	}
	return slices.Clone(f.accounts), nil
}
func (f *fake) QueryTransfers(tb.QueryFilter) ([]tb.Transfer, error) {
	return slices.Clone(f.transfers), nil
}
func (f *fake) CreateAccounts(a []tb.Account) ([]tb.CreateAccountResult, error) {
	f.writes++
	for _, r := range f.accounts {
		if r.ID == a[0].ID {
			return []tb.CreateAccountResult{{Status: tb.AccountExists, Timestamp: r.Timestamp}}, nil
		}
	}
	a[0].Timestamp = uint64(len(f.accounts) + 1)
	f.accounts = append(f.accounts, a[0])
	return []tb.CreateAccountResult{{Status: tb.AccountCreated, Timestamp: a[0].Timestamp}}, nil
}
func (f *fake) CreateTransfers(rows []tb.Transfer) ([]tb.CreateTransferResult, error) {
	f.writes++
	r := rows[0]
	r.Timestamp = uint64(len(f.transfers) + 3)
	f.transfers = append(f.transfers, r)
	return []tb.CreateTransferResult{{Timestamp: r.Timestamp, Status: tb.TransferCreated}}, nil
}
func host(db store, eng engine) *server {
	grants := map[[32]byte]grant{}
	for token, g := range map[string]grant{"admin": {"alpha", true, false, nil}, "operator": {"alpha", false, true, nil}, "viewer": {"alpha", false, false, nil}, "other": {"beta", true, false, nil}} {
		grants[sha256.Sum256([]byte(token))] = g
	}
	return &server{grants: grants, db: db, engine: eng}
}
func call(t *testing.T, s http.Handler, token, path, body string, want int) string {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s %s: %d want %d (%s)", token, path, body, w.Code, want, w.Body.String())
	}
	return w.Body.String()
}

const (
	ledger  = `{"kind":"ledger","ledger":80001,"requestId":"L","asset":"XAU"}`
	first   = `{"kind":"account","ledger":80001,"requestId":"A","account":"a","normal":"debit"}`
	second  = `{"kind":"account","ledger":80001,"requestId":"B","account":"b","normal":"credit"}`
	send    = `{"kind":"transfer","ledger":80001,"requestId":"T","debit":"a","credit":"b","amount":"9007199254740993"}`
	reserve = `{"kind":"reserve","ledger":80001,"requestId":"R","debit":"a","credit":"b","amount":"7"}`
	settle  = `{"kind":"post","ledger":80001,"requestId":"P","pendingId":"R"}`
	check   = "/reconciliation?ledger=80001"
)

func start(t *testing.T, s http.Handler) {
	call(t, s, "bad", "/ledgers", "", 403)
	call(t, s, "viewer", "/ledgers", ledger, 403)
	call(t, s, "admin", "/ledgers", ledger, 200)
	call(t, s, "admin", "/ledgers", ledger, 200)
	call(t, s, "admin", "/ledgers", strings.Replace(ledger, "XAU", "EUR", 1), 409)
	call(t, s, "other", check, "", 404)
	call(t, s, "other", "/ledgers", strings.Replace(ledger, "XAU", "USD", 1), 409)
	if !strings.Contains(call(t, s, "viewer", check, "", 200), `"accounts":[]`) {
		t.Fatal("nonempty chart")
	}
	call(t, s, "admin", "/accounts", first, 200)
	call(t, s, "admin", "/accounts", second, 200)
	call(t, s, "viewer", "/transfers", send, 403)
	call(t, s, "admin", "/transfers", send, 403)
	call(t, s, "operator", "/transfers", send, 200)
	call(t, s, "operator", "/transfers", send, 200)
	call(t, s, "operator", "/transfers", reserve, 200)
}
func TestRecovery(t *testing.T) {
	m := &memory{data: map[string]string{}}
	f := new(fake)
	s := host(m, f)
	for _, bad := range []string{`,"ledger":99999`, `,"tenant":"beta"`, `,"balance":"9"`, `,"asset":null`} {
		call(t, s, "admin", "/ledgers", strings.TrimSuffix(ledger, "}")+bad+"}", 400)
	}
	call(t, s, "admin", "/ledgers", strings.Replace(ledger, "80001", "101", 1), 409)
	call(t, s, "admin", "/ledgers", ledger, 200)
	if f.writes != 0 {
		t.Fatal("ledger provisioned engine")
	}
	m.lose = true
	call(t, s, "admin", "/accounts", first, 503)
	call(t, s, "viewer", check, "", 503)
	s = host(m, f)
	call(t, s, "admin", "/accounts", first, 200)
	call(t, s, "admin", "/accounts", second, 200)
	for _, a := range []string{"0", "0001", "0.0001", "-1", "340282366920938463463374607431768211456"} {
		call(t, s, "operator", "/transfers", strings.Replace(send, "9007199254740993", a, 1), 409)
	}
	call(t, s, "operator", "/transfers", send, 200)
	call(t, s, "operator", "/transfers", reserve, 200)
	if len(f.accounts) != 2 || len(f.transfers) != 2 {
		t.Fatal("duplicate")
	}
	a, b := &f.accounts[0], &f.accounts[1]
	a.DebitsPosted = tb.ToUint128(9007199254740993)
	b.CreditsPosted = a.DebitsPosted
	a.DebitsPending = tb.ToUint128(7)
	b.CreditsPending = a.DebitsPending
	mw, fw := m.writes, f.writes
	call(t, s, "viewer", check, "", 200)
	a.DebitsPosted = tb.ToUint128(3)
	b.CreditsPosted = a.DebitsPosted
	call(t, s, "viewer", check, "", 409)
	a.DebitsPosted = tb.ToUint128(9007199254740993)
	b.CreditsPosted = a.DebitsPosted
	b.CreditsPending = tb.ToUint128(0)
	call(t, s, "viewer", check, "", 409)
	f.missing = true
	call(t, s, "viewer", check, "", 503)
	f.missing = false
	f.changing = true
	call(t, s, "viewer", check, "", 503)
	f.changing = false
	f.accounts = f.accounts[:1]
	call(t, s, "viewer", check, "", 503)
	if mw != m.writes || fw != f.writes {
		t.Fatal("read caused write")
	}
}

func TestConnected(t *testing.T) {
	if os.Getenv("LATINUM_NEUTRAL_PROFILE") != "1" {
		t.Skip("disposable profile only")
	}
	db, port := replica(t)
	defer db.Close()
	s := host(profile{}, db)
	start(t, s)
	verify := func(posted, pending string) {
		t.Helper()
		var got struct {
			Accounts []totals `json:"accounts"`
		}
		body := call(t, s, "viewer", check, "", 200)
		if json.Unmarshal([]byte(body), &got) != nil || !slices.Equal(got.Accounts, []totals{{"a", "debit", posted, "0", pending, "0"}, {"b", "credit", "0", posted, "0", pending}}) {
			t.Fatal(body)
		}
		t.Log(body)
	}
	s = host(profile{}, db)
	verify("9007199254740993", "7")
	call(t, s, "operator", "/transfers", settle, 200)
	call(t, s, "operator", "/transfers", settle, 200)
	call(t, s, "operator", "/transfers", strings.Replace(settle, `"P"`, `"P2"`, 1), 409)
	verify("9007199254741000", "0")
	restart(t, port, "9007199254741000")
	call(t, s, "operator", "/transfers", strings.Replace(reserve, `"R"`, `"R2"`, 1), 200)
	call(t, s, "operator", "/transfers", `{"kind":"void","ledger":80001,"requestId":"V","pendingId":"R2"}`, 200)
	verify("9007199254741000", "0")
	restart(t, port, "9007199254741000")
	comparePartial(t, s, db, verify)
	restart(t, port, "9007199254741041")
	neverMinus(t, db, profile{}, "gamma", 80011, 60)
	olderAccounts(t, db, profile{}, "delta", 80012)
	overflow(&bench{t: t, db: db, store: profile{}, tenant: "epsilon", ledger: 80013})
	connectedBatches(t, db)
}
func replica(t *testing.T) (tb.Client, string) {
	const bin = "/app/tigerbeetle"
	file := filepath.Join(t.TempDir(), "registration.tigerbeetle")
	if out, err := exec.Command(bin, "format", "--cluster=7001", "--replica=0", "--replica-count=1", "--development", file).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	cmd := exec.Command(bin, "start", "--addresses=127.0.0.1:0", "--development", "--experimental", "--limit-request=1MiB", file)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	scan := bufio.NewScanner(pipe)
	re := regexp.MustCompile(`cluster=7001: listening on (127\.0\.0\.1:[0-9]+)$`)
	for scan.Scan() {
		if m := re.FindStringSubmatch(scan.Text()); m != nil {
			go func() {
				for scan.Scan() {
				}
			}()
			client, err := tb.NewClient(tb.ToUint128(7001), m[1])
			if err != nil {
				t.Fatal(err)
			}
			return client, strings.TrimPrefix(m[1], "127.0.0.1:")
		}
	}
	t.Fatal("replica unavailable")
	return nil, ""
}
func restart(t *testing.T, port, posted string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ledger-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	token := strings.Repeat("a", 40)
	data := []byte(`[{"tenant":"alpha","token":"` + token + `"}]`)
	if err := os.WriteFile(filepath.Join(dir, "access.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/ledger", dir, port)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	socket := filepath.Join(dir, "ledger.sock")
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	c := http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	defer c.CloseIdleConnections()
	req, _ := http.NewRequest("GET", "http://local"+check, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 || !strings.Contains(string(b), `"debitsPosted":"`+posted+`"`) {
		t.Fatalf("restart: %d %s %v", res.StatusCode, b, err)
	}
	t.Log("separate ledger process recovered", string(b))
}
