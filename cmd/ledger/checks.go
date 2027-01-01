package main

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/abakuc/latinum/internal/batch"
)

// checks runs at most one full check of a customer at a time, in the background.
// Payments continue meanwhile.
type checks struct {
	sync.Mutex
	running bool
	result  string // of the last one that this host ran
	work    sync.WaitGroup
}

// check starts a full check and returns false if one is already running.
func (c *customer) check(ctx context.Context, fresh bool) bool {
	c.checks.Lock()
	defer c.checks.Unlock()
	if c.checks.running || ctx.Err() != nil {
		return false
	}
	c.checks.running, c.checks.result = true, ""
	c.checks.work.Go(func() {
		result := "unknown"
		to, err := c.Point(ctx)
		if err == nil {
			_, err = c.Full(ctx, to, fresh)
		}
		switch err {
		case nil:
			result = "matched"
		case batch.ErrMismatch:
			result = "mismatch"
			c.sealer.Stop(err)
		}
		c.checks.Lock()
		c.checks.running, c.checks.result = false, result
		c.checks.Unlock()
	})
	return true
}

// schedule starts a full check whenever the last finished one is older than
// every. Without one, the time counts from now. An unfinished check continues at
// once where it stopped, because it may have found a difference before a restart.
func (c *customer) schedule(ctx context.Context, every time.Duration) {
	opened := time.Now()
	for {
		if m, err := c.Checked(ctx); err == nil {
			at, err := time.Parse(time.RFC3339, m.FinishedAt)
			if err != nil {
				at = opened
			}
			if m.Number > 0 && !m.Done || time.Since(at) >= every {
				c.check(ctx, false)
			}
		}
		select {
		case <-time.After(max(every/10, time.Millisecond)):
		case <-ctx.Done():
			return
		}
	}
}

// full answers on /checks. Its result covers every ledger of the customer, so a
// credential for one ledger cannot use it.
func (s *server) full(w http.ResponseWriter, r *http.Request, c *customer, g grant) {
	first := r.URL.RawQuery == "from=first"
	if g.Scope != nil || r.Method == "POST" && !g.Register {
		respond(w, 403, "denied")
		return
	}
	if r.URL.RawQuery != "" && !(first && r.Method == "POST") {
		respond(w, 400, "invalid")
		return
	}
	if r.Method == "POST" {
		if !c.check(s.batches.life(), first) {
			respond(w, 409, "running")
			return
		}
		respond(w, 202, "started")
		return
	}
	m, err := c.Checked(r.Context())
	if err != nil {
		fail(w, unknown)
		return
	}
	c.checks.Lock()
	running, result := c.checks.running, c.checks.result
	c.checks.Unlock()
	respond(w, 200, map[string]any{"running": running, "result": result, "batch": m.Batch, "seal": m.Seal, "lastFull": finished(m)})
}

// finished describes the last full check that matched, or nothing.
func finished(m batch.Mark) any {
	if m.FinishedAt == "" {
		return nil
	}
	return map[string]any{"batch": m.FinishedBatch, "at": m.FinishedAt}
}
