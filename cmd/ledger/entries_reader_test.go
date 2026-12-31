package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// written fills a store with a valid journal of n entries, as the host would.
func written(r *rand.Rand, n int) (*memory, []entry, []string) {
	m := &memory{data: map[string]string{}}
	var entries []entry
	var dones []string
	var open []string
	stamp := uint64(100)
	next := func() string { stamp += 1 + r.Uint64N(9); return strconv.FormatUint(stamp, 10) }
	for i := range n {
		e := entry{Request: fmt.Sprintf("r%d", i), Ledger: 80001}
		done := ""
		switch {
		case i == 0:
			e.Kind, e.Asset, done = "ledger", "XAU", "1"
		case i < 4:
			e.Kind, e.Account, e.Normal = "account", string(rune('a'+i-1)), []string{"debit", "credit", "credit"}[i-1]
			if done = next(); i != 2 {
				done += protectedMark
			}
		case len(open) > 0 && r.IntN(3) == 0:
			e.Kind, e.Pending = []string{"post", "void"}[r.IntN(2)], open[0]
			open = open[1:]
			done = next()
		default:
			e.Kind, e.Debit, e.Credit, e.Amount = "transfer", "a", "b", strconv.Itoa(1+r.IntN(99))
			switch r.IntN(6) {
			case 0:
				e.Kind = "reserve"
				open = append(open, e.Request)
				done = next()
			case 1:
				done = refusedMark + "exceeds_credits"
			case 2:
				e.Kind, e.SecondDebit, e.SecondCredit, e.SecondAmount = "linked", "a", "c", "5"
				done = next() + "," + next()
			default:
				done = next()
			}
		}
		intent, identity, slot := e.keys("alpha", i)
		for _, k := range []string{intent, identity, slot} {
			m.data[k] = e.text()
		}
		m.data[key("done", intent, e.text())] = done
		entries, dones = append(entries, e), append(dones, done)
	}
	return m, entries, dones
}

// A shelf answers lookups through a hook and counts how many overlap.
type shelf struct {
	mu            sync.Mutex
	data          map[string]string
	fail          string
	delay         func(k string) time.Duration
	now, most, of int
}

func (s *shelf) call(ctx context.Context, path string, args ...string) (string, error) {
	if path != "lookup" {
		panic("a load must not write")
	}
	s.mu.Lock()
	s.now++
	s.of++
	s.most = max(s.most, s.now)
	v := s.data[args[0]]
	s.mu.Unlock()
	if s.delay != nil {
		time.Sleep(s.delay(args[0]))
	}
	s.mu.Lock()
	s.now--
	s.mu.Unlock()
	if args[0] == s.fail || ctx.Err() != nil {
		return "", unknown
	}
	return v, nil
}

func same(t *testing.T, what string, m map[string]string) ([]record, error) {
	t.Helper()
	want, wantErr := journal{"alpha", &memory{data: m}}.loadInTurn(t.Context())
	s := &shelf{data: m}
	got, err := journal{"alpha", s}.load(t.Context())
	if err != wantErr || !slices.Equal(got, want) || s.most > readsAtOnce || s.now != 0 {
		t.Fatalf("%s: %d rows %v, expected %d rows %v, %d reads at once", what, len(got), err, len(want), wantErr, s.most)
	}
	return got, err
}

func TestReadsMatchTheSequentialReader(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	// Around every group end, then lengths at random, then the largest.
	for _, n := range []int{0, 1, 2, 3, 4, 6, 7, 8, 14, 15, 16, 30, 31, 32, 62, 63, 64, 94, 95, 96, 1 + r.IntN(400), 1 + r.IntN(400), capacity} {
		m, entries, _ := written(r, n)
		if rows, err := same(t, fmt.Sprint(n), m.data); err != nil || len(rows) != n {
			t.Fatal(n, len(rows), err)
		}
		if n == 0 || n > 100 {
			continue
		}
		// An unfinished last entry can continue, wherever the group ends.
		last := entries[n-1]
		intent, _, _ := last.keys("alpha", n-1)
		delete(m.data, key("done", intent, last.text()))
		if rows, err := same(t, fmt.Sprint(n, " unfinished"), m.data); err != unknown || len(rows) != n || rows[n-1] != (record{entry: last}) {
			t.Fatal(n, "unfinished", len(rows), err)
		}
	}
	m, _, _ := written(r, capacity)
	m.data[key("slot", "alpha", capacity)] = m.data[key("slot", "alpha", capacity-1)]
	if rows, err := (journal{"alpha", m}).load(t.Context()); err != unknown || rows != nil {
		t.Fatal("accepted more than the capacity", len(rows), err)
	}
}

func TestReadsNeverShortenTheJournal(t *testing.T) {
	const n = 80
	m, entries, dones := written(rand.New(rand.NewPCG(3, 4)), n)
	names := func(i int) map[string]string {
		intent, identity, slot := entries[i].keys("alpha", i)
		return map[string]string{"slot": slot, "intent": intent, "identity": identity, "result": key("done", intent, entries[i].text())}
	}
	// Slots 31 to 62 are read as one group.
	for _, i := range []int{31, 46, 62} {
		for what, k := range names(i) {
			for fault, change := range map[string]func(*shelf){
				"failed":  func(s *shelf) { s.fail = k },
				"missing": func(s *shelf) { delete(s.data, k) },
				"changed": func(s *shelf) { s.data[k] += "0" },
				"another": func(s *shelf) { s.data[k] = s.data[names(i - 1)[what]] },
			} {
				if what == "result" && fault == "changed" && !strings.HasPrefix(dones[i], refusedMark) {
					// A later timestamp is a valid result until it is compared.
					change = func(s *shelf) { s.data[k] = "0" + s.data[k] }
				}
				s := &shelf{data: map[string]string{}}
				for a, b := range m.data {
					s.data[a] = b
				}
				change(s)
				rows, err := journal{"alpha", s}.load(t.Context())
				if what == "result" && fault == "another" && strings.HasPrefix(dones[i-1], refusedMark) {
					// A borrowed refusal is well formed. Only the engine's own
					// transfers show it, in TestBorrowedRefusalIsAMismatch.
					if err != nil || len(rows) != n || rows[i].codes == "" {
						t.Error(i, len(rows), err)
					}
				} else if err != unknown || rows != nil {
					t.Errorf("%s %s at %d gave %d rows, %v", fault, what, i, len(rows), err)
				}
				if s.now != 0 {
					t.Error("a read outlived the load")
				}
			}
		}
	}
}

// With nothing after it to show a gap, only the failure itself can say that the
// last entry was not read.
func TestFailedReadAtTheEndIsNotTheEnd(t *testing.T) {
	for _, n := range []int{1, 2, 3, 40, 62, 63, 80} {
		m, entries, _ := written(rand.New(rand.NewPCG(9, 9)), n)
		intent, identity, slot := entries[n-1].keys("alpha", n-1)
		for _, k := range []string{slot, intent, identity, key("done", intent, entries[n-1].text()), key("slot", "alpha", n)} {
			rows, err := journal{"alpha", &shelf{data: m.data, fail: k}}.load(t.Context())
			if err != unknown || rows != nil {
				t.Errorf("%d entries, failed %s: %d rows, %v", n, k[:8], len(rows), err)
			}
		}
	}
}

func TestReadsKeepSlotOrder(t *testing.T) {
	const n = 80
	m, entries, _ := written(rand.New(rand.NewPCG(5, 6)), n)
	want, err := journal{"alpha", m}.loadInTurn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Later slots answer first.
	place := map[string]int{}
	for i, e := range entries {
		intent, identity, slot := e.keys("alpha", i)
		place[intent], place[identity], place[slot] = i, i, i
	}
	s := &shelf{data: m.data, delay: func(k string) time.Duration { return time.Duration(n-place[k]) * 50 * time.Microsecond }}
	got, err := journal{"alpha", s}.load(t.Context())
	if err != nil || !slices.Equal(got, want) || s.most < 2 {
		t.Fatal(len(got), err, s.most)
	}
	// Two payments in each other's place.
	var pair []int
	for i := 31; i < 62 && len(pair) < 2; i++ {
		if entries[i].Kind == "transfer" && want[i].codes == "" {
			pair = append(pair, i)
		}
	}
	a, b := key("slot", "alpha", pair[0]), key("slot", "alpha", pair[1])
	m.data[a], m.data[b] = m.data[b], m.data[a]
	if rows, err := (journal{"alpha", m}).load(t.Context()); err != unknown || rows != nil {
		t.Fatal("swapped payments accepted", len(rows), err)
	}
}

func TestReadsForOnePayment(t *testing.T) {
	m, entries, _ := written(rand.New(rand.NewPCG(7, 8)), 200)
	s := &shelf{data: m.data}
	c := &prefixStore{store: s}
	c.clear()
	j := journal{"alpha", c}
	if rows, err := j.load(t.Context()); err != nil || len(rows) != 200 {
		t.Fatal(len(rows), err)
	}
	// At most one group too many, and then only the next empty slot.
	if s.of < 4*len(entries)+1 || s.of > 4*len(entries)+groupLimit {
		t.Fatal("first load used", s.of)
	}
	s.of = 0
	if _, err := j.load(t.Context()); err != nil || s.of != 1 {
		t.Fatal("remembered load used", s.of, err)
	}
	// Reconciliation reads everything again.
	s.of = 0
	c.clear()
	if _, err := j.load(t.Context()); err != nil || s.of < 4*len(entries)+1 {
		t.Fatal("second load used", s.of, err)
	}
}

func TestBorrowedRefusalIsAMismatch(t *testing.T) {
	m := &memory{data: map[string]string{}}
	f := &fake{}
	start(t, host(m, f))
	var e entry
	if err := json.Unmarshal([]byte(send), &e); err != nil {
		t.Fatal(err)
	}
	intent, _, _ := e.keys("alpha", 3)
	k := key("done", intent, e.text())
	if m.data[k] == "" {
		t.Fatal("no such result")
	}
	m.data[k] = refusedMark + "exceeds_credits"
	if body := call(t, host(m, f), "viewer", check, "", 409); !strings.Contains(body, "mismatch") {
		t.Fatal(body)
	}
}

// swinging changes one record after the first complete load.
type swinging struct {
	*memory
	mu    sync.Mutex
	k     string
	reads int
}

func (s *swinging) call(ctx context.Context, path string, args ...string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.memory.call(ctx, path, args...)
	if path == "lookup" && args[0] == s.k {
		if s.reads++; s.reads > 1 {
			n, _ := strconv.Atoi(v)
			v = strconv.Itoa(n + 1)
		}
	}
	return v, err
}

func TestSecondLoadNoticesAChange(t *testing.T) {
	m := &memory{data: map[string]string{}}
	f := &fake{}
	start(t, host(m, f))
	call(t, host(m, f), "operator", "/transfers", send, 200)
	var e entry
	if err := json.Unmarshal([]byte(send), &e); err != nil {
		t.Fatal(err)
	}
	intent, _, _ := e.keys("alpha", 3)
	s := &swinging{memory: m, k: key("done", intent, e.text())}
	if m.data[s.k] == "" {
		t.Fatal("no such result")
	}
	c := &prefixStore{store: s}
	c.clear()
	body := call(t, host(c, f), "viewer", check, "", 503)
	if s.reads != 2 {
		t.Fatal(s.reads, body)
	}
}

// loadInTurn is the reader this one replaced, kept to compare them.
func (j journal) loadInTurn(ctx context.Context) ([]record, error) {
	rows := []record{}
	for n := 0; n <= capacity; n++ {
		raw, err := j.read(ctx, key("slot", j.tenant, n))
		if err != nil {
			return nil, unknown
		}
		if raw == "" {
			return rows, nil
		}
		var e entry
		if n == capacity || json.Unmarshal([]byte(raw), &e) != nil || raw != e.text() || !valid(rows, e) {
			return nil, unknown
		}
		intent, identity, _ := e.keys(j.tenant, n)
		for _, k := range []string{intent, identity} {
			if v, err := j.read(ctx, k); err != nil || v != raw {
				return nil, unknown
			}
		}
		done, err := j.read(ctx, key("done", intent, raw))
		if err != nil {
			return nil, unknown
		}
		if done == "" {
			return append(rows, record{entry: e}), unknown
		}
		if codes, ok := strings.CutPrefix(done, refusedMark); ok {
			if e.Kind == "ledger" || e.Kind == "account" || !recordable(codes, e.Kind == "linked") {
				return nil, unknown
			}
			rows = append(rows, record{entry: e, codes: codes})
			continue
		}
		protected := false
		if e.Kind == "account" {
			done, protected = strings.CutSuffix(done, protectedMark)
		}
		var second uint64
		if e.Kind == "linked" {
			var rest string
			done, rest, _ = strings.Cut(done, ",")
			second, err = strconv.ParseUint(rest, 10, 64)
			if err != nil || strconv.FormatUint(second, 10) != rest {
				return nil, unknown
			}
		}
		stamp, err := strconv.ParseUint(done, 10, 64)
		if err != nil || stamp == 0 || e.Kind == "linked" && second <= stamp || strconv.FormatUint(stamp, 10) != done {
			return nil, unknown
		}
		rows = append(rows, record{entry: e, stamp: stamp, second: second, protected: protected})
	}
	return nil, unknown
}
