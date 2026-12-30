package approval

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/abakuc/latinum/internal/book"
)

// refusalDesk releases two payments, "sale" and "other", and a refund of
// "sale", in north/gbp7. Each needs one vote.
type refusalDesk struct {
	t     *testing.T
	e     *Engine
	state State
	now   int64
}

func newRefusalDesk(t *testing.T) *refusalDesk {
	d := &refusalDesk{t: t, e: templateEngine(t), now: 1000}
	var err error
	if d.state, err = Initial("north/gbp7"); err != nil {
		t.Fatal(err)
	}
	d.step("owner", Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury"}, Evidence{})
	d.step("owner", Command{Action: "test", Draft: d.state.Draft.ID}, Evidence{Provider: "passkey", Draft: d.state.Draft.ID, People: d.e.directory.operators("north/gbp7")})
	d.step("deputy", Command{Action: "activate", Draft: d.state.Draft.ID}, Evidence{})
	return d
}

func (d *refusalDesk) actor(p string) Actor { return Actor{"north/gbp7", p, d.state.Generation} }

func (d *refusalDesk) try(p string, c Command, proof Evidence) (State, error) {
	d.now++
	return d.e.Transition(d.t.Context(), d.state, d.actor(p), c, d.now, proof)
}

func (d *refusalDesk) step(p string, c Command, proof Evidence) {
	d.t.Helper()
	next, err := d.try(p, c, proof)
	if err != nil {
		d.t.Fatal(c.Action, c.ID, err)
	}
	d.state = next
}

func (d *refusalDesk) submit(id string, r book.Request) error {
	c := Command{ID: id, Action: "submit", Request: &r}
	preview, err := d.e.Preview(d.t.Context(), d.state, d.actor("alice"), c, d.now)
	if err != nil {
		return err
	}
	c.PreviewDigest = preview.Digest
	next, err := d.try("alice", c, Evidence{})
	if err == nil {
		d.state = next
	}
	return err
}

func (d *refusalDesk) item(id string) Item {
	for _, x := range d.state.Items {
		if x.ID == id {
			return x
		}
	}
	d.t.Fatal("no item", id)
	return Item{}
}

func (d *refusalDesk) release(id string, r book.Request) {
	d.t.Helper()
	if err := d.submit(id, r); err != nil {
		d.t.Fatal("submit", id, err)
	}
	d.step("bob", Command{Action: "approve", ID: id, Seal: d.item(id).Seal}, Evidence{})
	if d.item(id).Status != "released" {
		d.t.Fatal("not released", id)
	}
}

func payment(ref, amount string) book.Request {
	return book.Request{Template: "payment", Reference: ref, Postings: []book.Posting{{Debit: "escrow", Credit: "beneficiary", Amount: amount}}}
}

func refund(ref, original string) book.Request {
	return book.Request{Template: "refund", Reference: ref, Original: original, Postings: []book.Posting{{Debit: "beneficiary", Credit: "escrow", Amount: "3"}}}
}

func (d *refusalDesk) facts(id string) Evidence {
	return Evidence{Refusal: &Refusal{ID: id, Seal: d.item(id).Seal, Journal: true, Definite: true, Absent: true, Codes: []string{"exceeds_credits"}}}
}

func closeCommand(x Item) Command { return Command{Action: "close", ID: x.ID, Seal: x.Seal} }

// Every guard of the Close rule refuses on its own and leaves state unchanged.
func TestCloseGuards(t *testing.T) {
	d := newRefusalDesk(t)
	d.release("sale", payment("sale-ref", "5"))
	d.release("other", payment("other-ref", "7"))
	if err := d.submit("open", payment("open-ref", "2")); err != nil {
		t.Fatal(err)
	}
	sale := d.item("sale")
	good := d.facts("sale")
	with := func(edit func(*Refusal)) Evidence {
		r := *good.Refusal
		r.Codes = slices.Clone(r.Codes)
		edit(&r)
		return Evidence{Refusal: &r}
	}
	before, err := json.Marshal(d.state)
	if err != nil {
		t.Fatal(err)
	}
	for name, attempt := range map[string]struct {
		person string
		c      Command
		proof  Evidence
	}{
		"maker":            {"alice", closeCommand(sale), good},
		"reviewer":         {"bob", closeCommand(sale), good},
		"wrong seal":       {"owner", Command{Action: "close", ID: "sale", Seal: d.item("other").Seal}, good},
		"no seal":          {"owner", Command{Action: "close", ID: "sale"}, good},
		"no facts":         {"owner", closeCommand(sale), Evidence{}},
		"facts for other":  {"owner", closeCommand(sale), d.facts("other")},
		"facts seal":       {"owner", closeCommand(sale), with(func(r *Refusal) { r.Seal = d.item("other").Seal })},
		"facts id":         {"owner", closeCommand(sale), with(func(r *Refusal) { r.ID = "other" })},
		"journal":          {"owner", closeCommand(sale), with(func(r *Refusal) { r.Journal = false })},
		"present":          {"owner", closeCommand(sale), with(func(r *Refusal) { r.Absent = false })},
		"not definite":     {"owner", closeCommand(sale), with(func(r *Refusal) { r.Definite = false; r.Codes = nil })},
		"definite no code": {"owner", closeCommand(sale), with(func(r *Refusal) { r.Codes = nil })},
		"bad code":         {"owner", closeCommand(sale), with(func(r *Refusal) { r.Codes = []string{"Exceeds credits"} })},
		"open item":        {"owner", closeCommand(d.item("open")), d.facts("open")},
		"unknown item":     {"owner", Command{Action: "close", ID: "missing", Seal: sale.Seal}, good},
	} {
		if _, err := d.try(attempt.person, attempt.c, attempt.proof); err == nil {
			t.Fatal(name, "closed")
		}
	}
	after, err := json.Marshal(d.state)
	if err != nil || string(before) != string(after) {
		t.Fatal("refused close changed state")
	}

	view := func() map[string]any {
		v, err := d.e.View(t.Context(), d.state, d.actor("owner"), d.now)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	spent := view()["spent"]
	charges, outbox := slices.Clone(d.state.Charges), slices.Clone(d.state.Outbox)
	d.step("owner", closeCommand(sale), good)
	closed := d.item("sale")
	if closed.Status != "refused" || closed.Seal != sale.Seal || !slices.Equal(closed.Votes, sale.Votes) {
		t.Fatal("close did not keep the sealed item", closed)
	}
	if len(d.state.Closures) != 1 || !closureEqual(d.state.Closures[0], Closure{ID: "sale", Person: "owner", At: d.now, Codes: []string{"exceeds_credits"}}) {
		t.Fatal("closure record", d.state.Closures)
	}
	if d.state.Event == nil || d.state.Event.Action != "close" || d.state.Event.Person != "owner" {
		t.Fatal("close is not an attributed event")
	}
	// Decision 3: the charge keeps counting toward the 24-hour limit.
	if !slices.Equal(d.state.Charges, charges) || !slices.Equal(d.state.Outbox, outbox) || view()["spent"] != spent {
		t.Fatal("close changed the charge or outbox")
	}
	rows, err := d.e.Released(t.Context(), d.state)
	if err != nil || len(rows) != 2 || rows[0].Status != "refused" || rows[1].Status != "released" {
		t.Fatal("closed release not admitted", err)
	}
	if _, err := d.try("deputy", closeCommand(sale), good); err == nil {
		t.Fatal("closed twice")
	}
	// Decision 4: the reference stays consumed, so a retry needs a new one.
	if err := d.submit("retry", payment("sale-ref", "5")); err == nil {
		t.Fatal("refused reference reused")
	}
	// A retry is a new instruction with a new seal and full approval.
	d.release("retry", payment("sale-retry", "5"))
	if d.item("retry").Seal == sale.Seal || len(d.state.Charges) != 3 {
		t.Fatal("retry did not need its own approval and charge")
	}
}

func closureEqual(a, b Closure) bool {
	return a.ID == b.ID && a.Person == b.Person && a.At == b.At && slices.Equal(a.Codes, b.Codes)
}

// A refund of a closed original is refused at proposal and at vote. One
// released before the closure is closed only after its original, never sent.
func TestClosedOriginalDependants(t *testing.T) {
	d := newRefusalDesk(t)
	d.release("sale", payment("sale-ref", "5"))
	if err := d.submit("pending", refund("pending-ref", "sale")); err != nil {
		t.Fatal(err)
	}
	d.release("early", refund("early-ref", "sale"))
	early := d.item("early")
	never := Evidence{Refusal: &Refusal{ID: "early", Seal: early.Seal, Journal: true, Absent: true, Codes: []string{}}}
	if _, err := d.try("owner", closeCommand(early), never); err == nil {
		t.Fatal("dependant closed before its original")
	}
	d.step("owner", closeCommand(d.item("sale")), d.facts("sale"))
	if !DependsOnClosed(d.state, d.item("early")) || DependsOnClosed(d.state, d.item("sale")) {
		t.Fatal("dependency not reported")
	}
	if err := d.submit("late", refund("late-ref", "sale")); err == nil {
		t.Fatal("refund of a closed original proposed")
	}
	if _, err := d.try("bob", Command{Action: "approve", ID: "pending", Seal: d.item("pending").Seal}, Evidence{}); err == nil {
		t.Fatal("refund of a closed original approved")
	}
	// The already released refund was never sent: no batch is journalled.
	d.step("owner", closeCommand(early), never)
	if d.item("early").Status != "refused" {
		t.Fatal("dependant not closed")
	}
	if rows, err := d.e.Released(t.Context(), d.state); err != nil || len(rows) != 2 {
		t.Fatal("closed dependant not admitted", err)
	}
}

// Released refuses a closed item whose record is missing or altered.
func TestClosureIntegrity(t *testing.T) {
	d := newRefusalDesk(t)
	d.release("sale", payment("sale-ref", "5"))
	d.step("owner", closeCommand(d.item("sale")), d.facts("sale"))
	if _, err := d.e.Released(t.Context(), d.state); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*State){
		"no record":      func(s *State) { s.Closures = nil },
		"reviewer":       func(s *State) { s.Closures[0].Person = "bob" },
		"maker":          func(s *State) { s.Closures[0].Person = "alice" },
		"before charge":  func(s *State) { s.Closures[0].At = s.Charges[0].At - 1 },
		"future":         func(s *State) { s.Closures[0].At = s.Clock + 1 },
		"no codes":       func(s *State) { s.Closures[0].Codes = nil },
		"bad code":       func(s *State) { s.Closures[0].Codes = []string{"Refused!"} },
		"duplicate":      func(s *State) { s.Closures = append(s.Closures, s.Closures[0]) },
		"orphan":         func(s *State) { s.Closures = append(s.Closures, Closure{ID: "other", Person: "owner", At: s.Clock}) },
		"reopened":       func(s *State) { s.Items[0].Status = "released" },
		"refused unsent": func(s *State) { s.Outbox, s.Charges = nil, nil },
	} {
		var v State
		raw, _ := json.Marshal(d.state)
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		mutate(&v)
		if _, err := d.e.Released(t.Context(), v); err == nil {
			t.Fatal(name, "accepted")
		}
	}
}
