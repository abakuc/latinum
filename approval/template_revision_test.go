package approval

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/abakuc/latinum/internal/book"
)

// Exercise the revision-one contract before adding any new revision.
// Recompute the envelope for invalid revisions to exercise semantic replay.
func TestTemplateRevisionBinding(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("build decisions first")
	}
	wasm, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	d, err := Original()
	if err != nil {
		t.Fatal(err)
	}
	const scope = "north/gbp7"
	d.Workspaces[0].Scope = scope
	d.Workspaces[0].Accounts = book.Chart{"revenue:fees": "revenue"}
	e, err := NewWithDirectory(ctx, wasm, d)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close(ctx)
	state, err := Initial(scope)
	if err != nil {
		t.Fatal(err)
	}
	now := int64(1000)
	actor := func(person string) Actor { return Actor{scope, person, state.Generation} }
	apply := func(person string, c Command) {
		t.Helper()
		now++
		var evidence Evidence
		if c.Action == "test" {
			evidence = Evidence{Provider: "passkey", Draft: c.Draft, People: d.operators(scope)}
		}
		next, err := e.Transition(ctx, state, actor(person), c, now, evidence)
		if err != nil {
			t.Fatal(c.Action, c.ID, err)
		}
		state = next
	}
	restore := func() State {
		t.Helper()
		raw, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		var restored State
		if err = json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		return restored
	}
	apply("owner", Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury"})
	apply("owner", Command{Action: "test", Draft: state.Draft.ID})
	apply("deputy", Command{Action: "activate", Draft: state.Draft.ID})
	for i, r := range []book.Request{
		{Template: "payment", Reference: "sale", Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "7"}}},
		{Template: "split", Reference: "invoice", Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "5"}, {Debit: "escrow", Credit: "revenue:fees", Amount: "2"}}},
		{Template: "refund", Reference: "partial", Original: "invoice", Postings: []book.Posting{{Debit: "beneficiary", Credit: "escrow", Amount: "3"}}},
		{Template: "reversal", Reference: "remainder", Original: "invoice"},
	} {
		c := Command{Action: "submit", ID: r.Reference, Request: &r}
		preview, err := e.Preview(ctx, state, actor("alice"), c, now)
		if err != nil || preview.Plan.Revision != 1 || preview.Required != 1 {
			t.Fatal(r.Template, err)
		}
		for _, revision := range []int{0, 2} {
			altered := preview.Plan
			altered.Revision = revision
			c.PreviewDigest = digest("plan", scope, state.Generation, c.ID, "alice", altered, preview.Required)
			if _, err = e.Transition(ctx, state, actor("alice"), c, now+1, Evidence{}); err == nil {
				t.Fatal(r.Template, "preview", revision)
			}
		}
		c.PreviewDigest = preview.Digest
		apply("alice", c)
		for _, revision := range []int{0, 2} {
			changed := restore()
			x := &changed.Items[i]
			x.Plan.Revision = revision
			x.Seal = x.seal(scope)
			if _, err = e.Transition(ctx, changed, actor("bob"), Command{Action: "approve", ID: c.ID, Seal: x.Seal}, now+1, Evidence{}); err == nil {
				t.Fatal(r.Template, "vote", revision)
			}
		}
		apply("bob", Command{Action: "approve", ID: c.ID, Seal: state.Items[i].Seal})
		before := book.Hash(state)
		apply("alice", c)
		if book.Hash(state) != before {
			t.Fatal(r.Template, "retry changed state")
		}
		state = restore()
		if rows, err := e.Released(ctx, state); err != nil || len(rows) != i+1 {
			t.Fatal(r.Template, "recovery", err)
		}
		for _, revision := range []int{0, 2} {
			changed := restore()
			x := &changed.Items[i]
			x.Plan.Revision = revision
			x.Seal = x.seal(scope)
			changed.Outbox[i].Seal = x.Seal
			if _, err = e.Released(ctx, changed); err == nil {
				t.Fatal(r.Template, "release", revision)
			}
		}
	}
}
