package approval

import (
	"context"
	"os"
	"testing"

	"github.com/abakuc/latinum/internal/book"
)

func TestReviewFloor(t *testing.T) {
	ctx := context.Background()
	if os.Getenv("LATINUM_WASM") == "" {
		t.Skip("build decisions first")
	}
	wasm, err := os.ReadFile(os.Getenv("LATINUM_WASM"))
	if err != nil {
		t.Fatal(err)
	}
	directory, err := Original()
	if err != nil {
		t.Fatal(err)
	}
	const scope = "north/gbp7"
	directory.Workspaces[0].Scope = scope
	engine, err := NewWithDirectory(ctx, wasm, directory)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close(ctx)
	state, _ := Initial(scope)
	now := int64(1000)
	actor := func(id string) Actor { return Actor{Scope: scope, Person: id, Generation: state.Generation} }
	step := func(id string, c Command, ok bool) {
		t.Helper()
		now++
		var evidence Evidence
		if c.Action == "test" {
			evidence = Evidence{Provider: "passkey", Draft: c.Draft, People: directory.operators(scope)}
		}
		next, err := engine.Transition(ctx, state, actor(id), c, now, evidence)
		if (err == nil) != ok {
			t.Fatalf("%s %s: allowed=%t, error=%v", id, c.Action, ok, err)
		}
		if ok {
			state = next
		}
	}
	configure := func(dual bool) {
		step("owner", Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury", AlwaysDual: dual}, true)
		key := state.Draft.ID
		step("owner", Command{Action: "test", Draft: key}, true)
		step("owner", Command{Action: "activate", Draft: key}, false)
		step("deputy", Command{Action: "activate", Draft: "stale"}, false)
		step("deputy", Command{Action: "activate", Draft: key}, true)
	}
	configure(false)
	cmd := Command{ID: "sample", Action: "submit", Request: &book.Request{Template: "payment", Reference: "one", Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "1"}}}}
	preview, err := engine.Preview(ctx, state, actor("alice"), cmd, now)
	if err != nil || preview.Required != 1 {
		t.Fatal("default tier", err)
	}
	configure(true)
	cmd.PreviewDigest = preview.Digest
	step("alice", cmd, false)
	preview, err = engine.Preview(ctx, state, actor("alice"), cmd, now)
	if err != nil || preview.Required != 2 {
		t.Fatal("dual tier", err)
	}
	cmd.PreviewDigest = preview.Digest
	step("alice", cmd, true)
	vote := Command{ID: "sample", Action: "approve", Seal: state.Items[0].Seal}
	step("bob", vote, true)
	if len(state.Outbox) != 0 {
		t.Fatal("single vote released")
	}
	step("bob", vote, false)
	step("bob", Command{ID: "sample", Action: "reject", Seal: state.Items[0].Seal}, false)
	step("carol", vote, true)
	step("alice", Command{Action: "submit", ID: "blocked", Amount: "1000000000", Payee: "Supplier"}, false)
	step("alice", Command{Action: "submit", ID: "quick", Amount: "1", Payee: "Supplier"}, true)
	if state.Items[1].Required != 2 {
		t.Fatal("quick route bypassed floor")
	}
	configure(false)
	if state.Items[1].Status != "superseded" {
		t.Fatal("stale instruction")
	}
	if released, err := engine.Released(ctx, state); err != nil || len(released) != 1 {
		t.Fatal("historical release", err)
	}
}
