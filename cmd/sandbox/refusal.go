package main

// Host facts for closing a refused release (specs/refusal). Only the sender
// owns the journal and the ledger client, so it alone establishes them. The
// identity gateway asks over the private socket and passes the answer to the
// desk with the close command. The desk checks the person, the seal and the
// release; this side reports what the journal and the ledger show.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/abakuc/latinum/approval"
	tb "github.com/tigerbeetle/tigerbeetle-go"
)

func (w *worker) facts(ctx context.Context, scope string, revision int64, id string) (approval.Refusal, error) {
	version, body, err := w.db.latest(ctx, scope)
	if err != nil {
		return approval.Refusal{}, err
	}
	var s approval.State
	if json.Unmarshal([]byte(body), &s) != nil || s.Scope != scope || s.Revision != version || version != revision {
		return approval.Refusal{}, mismatch
	}
	released, err := w.engine.Released(ctx, s)
	if err != nil {
		return approval.Refusal{}, err
	}
	i := slices.IndexFunc(released, func(x approval.Item) bool { return x.ID == id })
	if i < 0 || released[i].Status != "released" {
		return approval.Refusal{}, mismatch
	}
	x := released[i]
	holds, posts := batches(scope, x)
	r := approval.Refusal{ID: x.ID, Seal: x.Seal, Journal: true, Codes: []string{}}
	for _, batch := range [][]tb.Transfer{holds, posts} {
		token := batch[0].ID.BigInt().String()
		phase, journalled, err := w.db.phase(ctx, token)
		if err != nil {
			return approval.Refusal{}, err
		}
		if !journalled {
			continue
		}
		if phase != "refused" {
			r.Journal = false
			continue
		}
		r.Definite = true
		codes, err := w.db.codes(ctx, token)
		if err != nil {
			return approval.Refusal{}, err
		}
		for _, c := range codes {
			if !slices.Contains(r.Codes, c) {
				r.Codes = append(r.Codes, c)
			}
		}
	}
	err = w.absent(append(holds, posts...))
	if err != nil && !errors.Is(err, mismatch) {
		return approval.Refusal{}, err
	}
	r.Absent = err == nil
	return r, nil
}

// refusalAPI answers GET /refusal for the identity gateway's close command.
func (w *worker) refusalAPI(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	scope := r.Header.Get("X-Scope")
	revision, err := strconv.ParseInt(r.Header.Get("X-Revision"), 10, 64)
	id := r.Header.Get("X-Transfer")
	if ledger(scope) == 0 || err != nil || revision < 1 || r.URL.RawQuery != "" || id == "" || len(id) > 32 {
		rw.WriteHeader(403)
		return
	}
	facts, err := w.facts(r.Context(), scope, revision, id)
	if err != nil {
		rw.WriteHeader(409)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(facts)
}
