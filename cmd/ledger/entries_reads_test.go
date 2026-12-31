package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
)

// Records are read in groups and checked in slot order. See specs/reads.
const (
	readsAtOnce = 16
	groupLimit  = 32
)

// fetch reads every key, at most readsAtOnce at a time. Values keep the order
// of the keys, whatever order the replies arrive in. One failure cancels the
// rest, and no read is still running when it returns.
func (j journal) fetch(ctx context.Context, keys []string) ([]string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	values := make([]string, len(keys))
	var missing []int
	for i, k := range keys {
		if values[i] = j.remembered(k); values[i] == "" {
			missing = append(missing, i)
		}
	}
	next := make(chan int)
	var failed bool
	var once sync.Once
	var workers sync.WaitGroup
	for range min(readsAtOnce, len(missing)) {
		workers.Go(func() {
			for i := range next {
				v, err := j.read(ctx, keys[i])
				if err != nil {
					once.Do(func() { failed = true; cancel() })
					return
				}
				values[i] = v
			}
		})
	}
send:
	for _, i := range missing {
		select {
		case next <- i:
		case <-ctx.Done():
			break send
		}
	}
	close(next)
	workers.Wait()
	if failed || ctx.Err() != nil {
		return nil, unknown
	}
	return values, nil
}

// remembered returns a record that needs no read, or nothing.
func (j journal) remembered(k string) string {
	if c, ok := j.db.(*prefixStore); ok {
		return c.remembered(k)
	}
	return ""
}

// slots reads from slot n: everything remembered, and up to group more. It
// returns the entries found and whether the journal ends after them.
func (j journal) slots(ctx context.Context, n, group int) ([]string, bool, error) {
	var keys []string
	alone := group == 1
	for i := n; i <= capacity; i++ {
		k := key("slot", j.tenant, i)
		if j.remembered(k) == "" {
			if group == 0 {
				break
			}
			group--
		}
		keys = append(keys, k)
	}
	values, err := j.fetch(ctx, keys)
	if err != nil {
		return nil, false, unknown
	}
	for i, v := range values {
		if v != "" {
			continue
		}
		// An entry after an empty slot means that a record is missing.
		for _, later := range values[i:] {
			if later != "" {
				return nil, false, unknown
			}
		}
		// With no slot after it in the group, look one further. A payment that
		// reads a single slot needs no look: the store refuses an occupied slot.
		if last := n + i; i+1 == len(values) && !alone && last < capacity {
			if after, err := j.read(ctx, key("slot", j.tenant, last+1)); err != nil || after != "" {
				return nil, false, unknown
			}
		}
		return values[:i], true, nil
	}
	if n+len(values) > capacity {
		return nil, false, unknown
	}
	return values, false, nil
}

// load returns the whole journal or unknown. With unknown it also returns the
// rows when only the result of the last entry is missing, so that the identical
// instruction can continue.
func (j journal) load(ctx context.Context) ([]record, error) {
	rows := []record{}
	var accountStamp, transferStamp uint64
	for group := 1; ; group = min(2*group, groupLimit) {
		found, ended, err := j.slots(ctx, len(rows), group)
		if err != nil {
			return nil, unknown
		}
		entries := make([]entry, len(found))
		keys := make([]string, 0, 3*len(found))
		for i, raw := range found {
			if json.Unmarshal([]byte(raw), &entries[i]) != nil || raw != entries[i].text() {
				return nil, unknown
			}
			intent, identity, _ := entries[i].keys(j.tenant, len(rows)+i)
			keys = append(keys, intent, identity, key("done", intent, raw))
		}
		values, err := j.fetch(ctx, keys)
		if err != nil {
			return nil, unknown
		}
		for i, e := range entries {
			intent, identity, done := values[3*i], values[3*i+1], values[3*i+2]
			if !valid(rows, e) || intent != found[i] || identity != found[i] {
				return nil, unknown
			}
			if done == "" {
				if i+1 < len(entries) {
					return nil, unknown
				}
				if !ended {
					if after, err := j.read(ctx, key("slot", j.tenant, len(rows)+1)); err != nil || after != "" {
						return nil, unknown
					}
				}
				return append(rows, record{entry: e}), unknown
			}
			r, ok := result(e, done)
			if !ok {
				return nil, unknown
			}
			// The engine stamps in slot order, so entries out of place show here.
			if r.stamp != 0 && e.Kind != "ledger" {
				last := &transferStamp
				if e.Kind == "account" {
					last = &accountStamp
				}
				if r.stamp <= *last {
					return nil, unknown
				}
				*last = max(r.stamp, r.second)
			}
			rows = append(rows, r)
		}
		if ended {
			return rows, nil
		}
	}
}

// result reads what the host recorded when the engine answered.
func result(e entry, done string) (record, bool) {
	if codes, ok := strings.CutPrefix(done, refusedMark); ok {
		return record{entry: e, codes: codes}, e.Kind != "ledger" && e.Kind != "account" && recordable(codes, e.Kind == "linked")
	}
	r := record{entry: e}
	if e.Kind == "account" {
		done, r.protected = strings.CutSuffix(done, protectedMark)
	}
	var err error
	if e.Kind == "linked" {
		var rest string
		done, rest, _ = strings.Cut(done, ",")
		r.second, err = strconv.ParseUint(rest, 10, 64)
		if err != nil || strconv.FormatUint(r.second, 10) != rest {
			return record{}, false
		}
	}
	r.stamp, err = strconv.ParseUint(done, 10, 64)
	if err != nil || r.stamp == 0 || e.Kind == "linked" && r.second <= r.stamp || strconv.FormatUint(r.stamp, 10) != done {
		return record{}, false
	}
	return r, true
}
