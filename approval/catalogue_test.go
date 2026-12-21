package approval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/book"
)

func templateEngine(t *testing.T) *Engine {
	t.Helper()
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("build decisions first")
	}
	wasm, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Original()
	if err != nil {
		t.Fatal(err)
	}
	d.Workspaces[0].Scope = "north/gbp7"
	e, err := NewWithDirectory(t.Context(), wasm, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close(t.Context()) })
	return e
}
func TestTemplateCorpus(t *testing.T) {
	e := templateEngine(t)
	fn := e.module.ExportedFunction("template_decide")
	if fn == nil {
		t.Fatal("missing export")
	}
	data, err := os.Open("../core/tests/template.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	scan := bufio.NewScanner(data)
	n := 0
	for scan.Scan() {
		var state, event, facts uint64
		var want int32
		if _, err := fmt.Sscan(scan.Text(), &state, &event, &facts, &want); err != nil {
			t.Fatal(err)
		}
		switch state {
		case 0, 17, 39, 55, 79:
		default:
			want = -1
		}
		got, err := fn.Call(t.Context(), state, event, facts)
		if err != nil || len(got) != 1 || int32(got[0]) != want {
			t.Fatal(scan.Text(), got, err)
		}
		n++
	}
	if n != 960 || scan.Err() != nil {
		t.Fatal(n, scan.Err())
	}
}

func TestTemplateSupersession(t *testing.T) {
	ctx := t.Context()
	e := templateEngine(t)
	const scope = "north/gbp7"
	state, err := Initial(scope)
	if err != nil {
		t.Fatal(err)
	}
	actor := func(p string) Actor { return Actor{scope, p, state.Generation} }
	now := int64(1000)
	step := func(p string, c Command) {
		t.Helper()
		now++
		var proof Evidence
		if c.Action == "test" {
			proof = Evidence{Provider: "passkey", Draft: c.Draft, People: e.directory.operators(scope)}
		}
		next, err := e.Transition(ctx, state, actor(p), c, now, proof)
		if err != nil {
			t.Fatal(c.Action, err)
		}
		state = next
	}
	step("owner", Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury", AlwaysDual: true})
	step("owner", Command{Action: "test", Draft: state.Draft.ID})
	step("deputy", Command{Action: "activate", Draft: state.Draft.ID})
	c := Command{ID: "order", Action: "submit", Request: &book.Request{Template: "payment", Reference: "sale", Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: "5"}}}}
	preview, err := e.Preview(ctx, state, actor("alice"), c, now)
	if err != nil {
		t.Fatal(err)
	}
	c.PreviewDigest = preview.Digest
	if _, err := e.AdvanceTemplate(state, "payment", 2); err == nil {
		t.Fatal("unknown revision")
	}
	// Only this comparison engine has a second resolver.
	second := templateKey{"payment", 2}
	e.templates[second] = func(scope string, chart book.Chart, r book.Request, prior map[string]book.Plan) (book.Plan, error) {
		p, err := escrow.Resolve(scope, chart, r, prior)
		p.Revision = 2
		return p, err
	}
	replaced, err := e.AdvanceTemplate(state, "payment", 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Transition(ctx, replaced, actor("alice"), c, now+1, Evidence{}); err == nil {
		t.Fatal("stale preview")
	}
	next, err := e.Preview(ctx, replaced, actor("alice"), c, now)
	if err != nil || next.Plan.Revision != 2 || next.Digest == preview.Digest {
		t.Fatal(next, err)
	}
	if _, err = e.AdvanceTemplate(replaced, "payment", 1); err == nil {
		t.Fatal("rollback")
	}
	step("alice", c)
	vote := Command{Action: "approve", ID: c.ID, Seal: state.Items[0].Seal}
	step("bob", vote)
	stale, err := e.AdvanceTemplate(state, "payment", 2)
	if err != nil || stale.Items[0].Status != "superseded" || len(stale.Outbox) != 0 {
		t.Fatal(err)
	}
	if _, err = e.Transition(ctx, stale, actor("carol"), vote, now+1, Evidence{}); err == nil {
		t.Fatal("late vote")
	}
	// Reverse the serial order. Once released, the same change must preserve the release.
	step("carol", vote)
	state, err = e.AdvanceTemplate(state, "payment", 2)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored State
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	restarted := templateEngine(t)
	if _, err = restarted.Transition(ctx, restored, actor("alice"), c, now+1, Evidence{}); err == nil {
		t.Fatal("old writer")
	}
	restarted.templates[second] = e.templates[second]
	rows, err := restarted.Released(ctx, restored)
	if err != nil || len(rows) != 1 || rows[0].Plan.Revision != 1 || rows[0].Seal != vote.Seal {
		t.Fatal("historical replay", err)
	}
	if retry, err := restarted.Transition(ctx, restored, actor("alice"), c, now+1, Evidence{}); err != nil || book.Hash(retry) != book.Hash(restored) {
		t.Fatal("changed effect", err)
	}
	delete(restarted.templates, templateKey{"payment", 1})
	if _, err := restarted.Released(ctx, restored); err == nil {
		t.Fatal("missing historical definition")
	}
}
