package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abakuc/latinum/internal/batch"
	"github.com/abakuc/latinum/internal/batch/doubles"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

// shared lets both hosts use one store, as in a real profile.
type shared struct {
	mu sync.Mutex
	*memory
}

func (s *shared) call(ctx context.Context, path string, args ...string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memory.call(ctx, path, args...)
}
func (s *shared) Get(ctx context.Context, k string) (string, error) { return s.call(ctx, "lookup", k) }
func (s *shared) Create(ctx context.Context, k, v string) (string, error) {
	if _, err := s.call(ctx, "commit", k, v); err != nil {
		return "", err
	}
	return s.Get(ctx, k)
}

type engineAndHistory interface {
	batch.Engine
	batch.History
}

func batchHost(t *testing.T, st batch.Store, db engineAndHistory) *server {
	s := &server{grants: host(nil, nil).grants}
	s.batches = &service{store: st, engine: db}
	t.Cleanup(s.batches.close)
	return s
}

func post(s http.Handler, token, path, body string) (int, string) {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w.Code, strings.TrimSpace(w.Body.String())
}

// sameAnswers sends one stream to the old and the new host. Every answer,
// total and statement must agree. The one difference is named in the design: a
// second capture or cancellation is refused, and was a conflict.
func sameAnswers(t *testing.T, old, new http.Handler, seed uint64, steps int) {
	t.Helper()
	const id = 80021
	start(t, new)
	start(t, old)
	setup := []string{fmt.Sprintf(`{"kind":"ledger","ledger":%d,"requestId":"L2","asset":"GBP"}`, id)}
	names := []string{"issuer", "alice", "bob", "carol"}
	for i, n := range names {
		normal := "credit"
		if i == 0 {
			normal = "debit"
		}
		setup = append(setup, fmt.Sprintf(`{"kind":"account","ledger":%d,"requestId":"open-%s","account":"%s","normal":"%s"}`, id, n, n, normal))
	}
	for i, body := range setup {
		path := "/accounts"
		if i == 0 {
			path = "/ledgers"
		}
		call(t, old, "admin", path, body, 200)
		call(t, new, "admin", path, body, 200)
	}
	r := rand.New(rand.NewPCG(seed, 7))
	var sent []entry
	closed, counts := map[string]bool{}, map[string]int{}
	for i := range steps {
		x := r.Perm(4)
		e := entry{Kind: "transfer", Ledger: id, Request: fmt.Sprint("s", i), Debit: names[x[0]], Credit: names[x[1]], Amount: fmt.Sprint(r.IntN(60) + 1)}
		if r.IntN(3) == 0 {
			e.Debit, e.Credit = "issuer", names[1+r.IntN(3)]
		}
		var holds []entry
		for _, h := range sent {
			if h.Kind == "reserve" {
				holds = append(holds, h)
			}
		}
		again := false
		switch k := r.IntN(12); {
		case k < 2:
			e.Kind = "reserve"
		case k == 2:
			e.Kind = "linked"
			e.SecondDebit, e.SecondCredit, e.SecondAmount = names[x[2]], names[x[3]], fmt.Sprint(r.IntN(60)+1)
		case k < 6 && len(holds) > 0:
			h := holds[r.IntN(len(holds))]
			e = entry{Kind: []string{"post", "void", "partial"}[r.IntN(3)], Ledger: id, Request: e.Request, Pending: h.Request}
			if e.Kind == "partial" {
				e.Amount = fmt.Sprint(r.IntN(60) + 1)
			}
		case k == 6 && len(sent) > 0:
			e, again = sent[r.IntN(len(sent))], true
		case k == 7 && len(sent) > 0:
			e, again = sent[r.IntN(len(sent))], true
			if e.Pending == "" {
				e.Amount += "1"
			} else {
				e.Pending = "other"
			}
		case k == 8:
			e.Credit = []string{"nobody", e.Debit}[r.IntN(2)]
		case k == 9:
			e.Amount = []string{"0", "01", "-1", "1.5"}[r.IntN(4)]
		}
		code, answer := post(old, "operator", "/transfers", e.text())
		gotCode, got := post(new, "operator", "/transfers", e.text())
		want := answer
		if e.Pending != "" && closed[e.Pending] && answer == `"conflict"` && got == `"refused"` {
			counts["refused instead of conflict"]++
			continue // The two hosts now differ about this request ID, so do not send it again.
		}
		if code != gotCode || got != want {
			t.Fatalf("step %d %s: old %d %s, new %d %s", i, e.text(), code, answer, gotCode, got)
		}
		counts[fmt.Sprint(code, " ", map[bool]string{true: "repeat", false: "first"}[again])]++
		if !again && (code == 200 || answer == `"refused"`) {
			sent = append(sent, e)
		}
		if code == 200 && e.Pending != "" {
			closed[e.Pending] = true
		}
		if i%25 == 24 || i == steps-1 {
			for _, path := range []string{"/reconciliation?ledger=80021", "/accounts?ledger=80021", "/reconciliation?ledger=80001", "/statements?ledger=80021&offset=0&end=0", "/ledgers"} {
				if a, b := call(t, old, "viewer", path, "", 200), call(t, new, "viewer", path, "", 200); a != b {
					t.Fatalf("step %d %s:\n%s\n%s", i, path, a, b)
				}
			}
			if a, b := refusals(t, old), refusals(t, new); a != b {
				t.Fatalf("step %d refusals:\n%s\n%s", i, a, b)
			}
		}
	}
	for _, need := range []string{"200 first", "200 repeat", "409 first", "409 repeat", "refused instead of conflict"} {
		if counts[need] == 0 {
			t.Fatal("the stream has no case of", need, counts)
		}
	}
	t.Log(steps, "instructions", counts)
}

func TestSameAnswers(t *testing.T) {
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			old := host(&memory{data: map[string]string{}}, doubles.NewEngine())
			sameAnswers(t, old, batchHost(t, doubles.NewStore(), doubles.NewEngine()), seed, 300)
		})
	}
}

// refusals reads every page. It leaves out second resolutions, which only the
// new host refuses and lists.
func refusals(t *testing.T, s http.Handler) string {
	t.Helper()
	out := ""
	for next, end := 0, 0; ; {
		var page struct {
			Next, End int
			Entries   []refusedEntry
		}
		if err := json.Unmarshal([]byte(call(t, s, "viewer", fmt.Sprintf("/refusals?ledger=80021&offset=%d&end=%d", next, end), "", 200)), &page); err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Entries {
			if !strings.HasPrefix(e.Codes[0], "pending_transfer_already_") {
				out += fmt.Sprintln(e.text(), e.Codes)
			}
		}
		if next, end = page.Next, page.End; next == end {
			return out
		}
	}
}

func TestFormatsStayApart(t *testing.T) {
	st := &shared{memory: &memory{data: map[string]string{}}}
	db := doubles.NewEngine()
	call(t, batchHost(t, st, db), "admin", "/ledgers", ledger, 200)
	writes := len(st.data)
	old := host(st, db)
	call(t, old, "admin", "/accounts", first, 503)
	call(t, old, "viewer", check, "", 503)
	if len(st.data) != writes || len(db.Accounts) != 0 {
		t.Fatal("the old host wrote to a new journal")
	}
	st = &shared{memory: &memory{data: map[string]string{}}}
	call(t, host(st, db), "admin", "/ledgers", ledger, 200)
	fresh := batchHost(t, st, db)
	call(t, fresh, "admin", "/accounts", first, 503)
	call(t, fresh, "viewer", "/ledgers", "", 503)
}

// stuck holds every payment on one ledger until it is released.
type stuck struct {
	*doubles.Engine
	ledger  uint32
	release chan struct{}
}

func (s stuck) CreateTransfers(rows []tb.Transfer) ([]tb.CreateTransferResult, error) {
	if rows[0].Ledger == s.ledger {
		<-s.release
	}
	return s.Engine.CreateTransfers(rows)
}

func TestOneCustomerNeverWaitsForAnother(t *testing.T) {
	db := stuck{doubles.NewEngine(), 80001, make(chan struct{})}
	s := batchHost(t, doubles.NewStore(), db)
	s.grants[sha256.Sum256([]byte("beta"))] = grant{"beta", true, true, nil}
	for _, x := range [][2]string{{"/ledgers", ledger}, {"/accounts", first}, {"/accounts", second}} {
		call(t, s, "admin", x[0], x[1], 200)
		call(t, s, "beta", x[0], strings.Replace(x[1], "80001", "80002", 1), 200)
	}
	held := make(chan int)
	go func() { code, _ := post(s, "operator", "/transfers", send); held <- code }()
	time.Sleep(20 * time.Millisecond)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 20 {
			body := strings.Replace(strings.Replace(send, "80001", "80002", 1), `"T"`, fmt.Sprintf(`"T%d"`, i), 1)
			if code, answer := post(s, "beta", "/transfers", body); code != 200 {
				t.Error(code, answer)
			}
		}
		// Reads of the held customer do not wait for its payment either.
		call(t, s, "viewer", check, "", 200)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Error("another customer waited")
	}
	select {
	case <-held:
		t.Error("the held payment was answered")
	default:
	}
	close(db.release)
	if code := <-held; code != 200 {
		t.Fatal(code)
	}
}

func TestBatchesAndPositions(t *testing.T) {
	batchesAndPositions(t, batchHost(t, doubles.NewStore(), doubles.NewEngine()))
}

func batchesAndPositions(t *testing.T, s http.Handler) {
	t.Helper()
	start(t, s)
	paid := `{"kind":"transfer","ledger":80001,"requestId":"B1","debit":"a","credit":"b","amount":"5","settledAt":"2024-03-01T09:30:00Z"}`
	over := `{"kind":"transfer","ledger":80001,"requestId":"B2","debit":"b","credit":"a","amount":"99999999999999999999"}`
	hold := `{"kind":"reserve","ledger":80001,"requestId":"B3","debit":"a","credit":"b","amount":"5"}`
	send := func(items ...string) string { return `{"entries":[` + strings.Join(items, ",") + `]}` }
	want := `{"answers":[{"requestId":"B1","answer":"ok"},{"requestId":"B2","answer":"refused","codes":["exceeds_credits"]},{"requestId":"B3","answer":"ok"}]}` + "\n"
	for range 2 {
		if got := call(t, s, "operator", "/batches", send(paid, over, hold), 200); got != want {
			t.Fatal(got)
		}
	}
	call(t, s, "viewer", "/batches", send(paid), 403)
	call(t, s, "operator", "/batches", send(ledger), 403)
	call(t, s, "operator", "/batches", send(paid, `{"kind":null}`), 400)
	call(t, s, "operator", "/batches", send(), 400)
	call(t, s, "operator", "/batches", send(paid)+"x", 400)
	call(t, s, "operator", "/batches", `{"entries":[`+paid+`],"tenant":"beta"}`, 400)
	if got := call(t, s, "operator", "/batches", send(hold, strings.Replace(settle, `"R"`, `"B3"`, 1)), 200); strings.Count(got, `"invalid"`) != 2 {
		t.Fatal(got)
	}
	// Another settled date is another instruction.
	call(t, s, "operator", "/transfers", strings.Replace(paid, "2024-03-01T", "2024-03-02T", 1), 409)
	call(t, s, "operator", "/transfers", paid, 200)

	var page struct {
		Entries []struct {
			Request               string `json:"requestId"`
			SettledAt, RecordedAt string
			Codes                 []string
		}
		Next     batch.Position
		To       uint64
		Complete bool
	}
	read := func(path string) {
		t.Helper()
		page.Entries = nil
		if err := json.Unmarshal([]byte(call(t, s, "viewer", path, "", 200)), &page); err != nil {
			t.Fatal(err)
		}
	}
	read("/statements?ledger=80001&batch=0&place=0&to=0")
	n := len(page.Entries)
	if !page.Complete || n != 7 || page.Entries[5].SettledAt != "2024-03-01T09:30:00Z" || page.Entries[6].SettledAt != "" || page.Entries[5].RecordedAt < "2026" {
		t.Fatalf("%+v", page)
	}
	read(fmt.Sprintf("/statements?ledger=80001&batch=%d&place=%d&to=0", page.Next.Batch, page.Next.Place))
	if len(page.Entries) != 0 || !page.Complete {
		t.Fatalf("%+v", page)
	}
	read("/refusals?ledger=80001&batch=0&place=0&to=0")
	if len(page.Entries) != 1 || page.Entries[0].Codes[0] != "exceeds_credits" {
		t.Fatalf("%+v", page)
	}
	for _, bad := range []string{"batch=0&place=0&to=999", "batch=999&place=0&to=0", "batch=-1&place=0&to=0", "batch=0&place=1000&to=0", "batch=00&place=0&to=0", "batch=0&place=0&to=0&x=1", "offset=1&end=0", "offset=0&end=99", "offset=01&end=2"} {
		call(t, s, "viewer", "/statements?ledger=80001&"+bad, "", 400)
	}
}

// shifted gives a host its own ledger numbers, and hides that from the test.
type shifted struct {
	http.Handler
	prefix string
}

func (s shifted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	there := strings.NewReplacer("80001", s.prefix+"01", "80021", s.prefix+"21")
	back := strings.NewReplacer(s.prefix+"01", "80001", s.prefix+"21", "80021")
	inner := httptest.NewRequest(r.Method, there.Replace(r.URL.RequestURI()), strings.NewReader(there.Replace(string(body))))
	inner.Header = r.Header
	got := httptest.NewRecorder()
	s.Handler.ServeHTTP(got, inner)
	w.WriteHeader(got.Code)
	_, _ = io.WriteString(w, back.Replace(got.Body.String()))
}

// connectedBatches runs both hosts on the real engine and this profile's
// store. A ledger belongs to one customer, so each host gets ledgers that no
// other test in this store uses.
func connectedBatches(t *testing.T, db tb.Client, port string) {
	t.Helper()
	remote := batch.Remote{URL: "http://127.0.0.1:8888"}
	moved := func(s http.Handler, grants map[[32]byte]grant, tenant string) http.Handler {
		for k, g := range grants {
			g.Tenant = map[string]string{"alpha": tenant, "beta": tenant + "-other"}[g.Tenant]
			grants[k] = g
		}
		return s
	}
	old, new, pages := host(profile{}, db), batchHost(t, remote, db), batchHost(t, remote, db)
	sameAnswers(t, shifted{moved(old, old.grants, "old"), "970"}, shifted{moved(new, new.grants, "new"), "980"}, 1, 60)
	batchesAndPositions(t, shifted{moved(pages, pages.grants, "pages"), "990"})
	batchesNeverMinus(t, remote, db, 98011, 60)
	// A separate process reads the same journal. It refuses the older one.
	restart(t, port, "pages", "/reconciliation?ledger=99001", 200, `"debitsPosted":"9007199254740998"`)
	restart(t, port, "alpha", check, 503, "unknown")
}
