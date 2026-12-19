package approval

import (
	"context"
	"os"
	"strings"
	"testing"
)

type fixture struct {
	State
	binding  string
	conflict bool
}

func (f *fixture) Load(context.Context, string) (State, error) { return f.State, nil }
func (f *fixture) Commit(_ context.Context, prev int64, next State) error {
	if f.conflict || prev != f.Revision {
		return ErrRefused
	}
	f.State = next
	return nil
}
func (f *fixture) BeginStepUp(_ context.Context, token, binding string) (string, string, error) {
	f.binding = binding
	return "id", "options", nil
}
func (f *fixture) FinishStepUp(_ context.Context, token, id, binding string, response []byte) (string, error) {
	old := f.binding
	f.binding = ""
	if binding != old || string(response) != "verified" {
		return "", ErrRefused
	}
	return "rotated", nil
}
func TestBoundApproval(t *testing.T) {
	ctx := context.Background()
	wasm := os.Getenv("LATINUM_WASM")
	if wasm == "" {
		t.Skip("requires compiled decisions module")
	}
	b, err := os.ReadFile(wasm)
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close(ctx)
	state, _ := Initial("north/gbp")
	f := &fixture{State: state}
	actor := Actor{Scope: state.Scope, Person: "owner"}
	r := Request{Actor: actor, Command: Command{Action: "draft", Provider: "passkey", Makers: "operations", Reviewers: "treasury"}}
	s := Service[string, string]{e, f, f, func(context.Context, string, State, Command) (Actor, Evidence, error) { return actor, Evidence{}, nil }}
	browser := strings.Repeat("a", 32)
	begin := func() {
		if _, _, err := s.Begin(ctx, "session", browser, r); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(q Request) error {
		_, err := s.Finish(ctx, "session", browser, "id", q, []byte("verified"))
		return err
	}
	begin()
	changed := r
	changed.Command.Provider = "work"
	if grant, err := s.Finish(ctx, "session", browser, "id", changed, []byte("verified")); err == nil || grant != "" {
		t.Fatal("changed binding accepted")
	}
	if f.Revision != 0 {
		t.Fatal("changed request")
	}
	begin()
	actor.Person = "deputy"
	if finish(r) == nil {
		t.Fatal("substitution")
	}
	actor = r.Actor
	begin()
	f.conflict = true
	if finish(r) == nil || f.Revision != 0 {
		t.Fatal("stale commit")
	}
	f.conflict = false
	begin()
	if finish(r) != nil || f.Revision != 1 || f.Draft == nil {
		t.Fatal("draft missing")
	}
	if finish(r) == nil {
		t.Fatal("replay")
	}
}
