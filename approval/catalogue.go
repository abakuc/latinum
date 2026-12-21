package approval

import (
	"context"
	"maps"
	"slices"

	"github.com/abakuc/latinum/domains/escrow"
	"github.com/abakuc/latinum/internal/book"
)

type templateKey struct {
	name     string
	revision int
}
type resolver func(string, book.Chart, book.Request, map[string]book.Plan) (book.Plan, error)
type catalogue map[templateKey]resolver

// Revision one is the only published implementation. Retain this function
// and its fixtures when adding an incompatible resolver under a new key.
var templateNames = escrow.Templates()

func published() catalogue {
	c := catalogue{}
	for _, name := range templateNames {
		c[templateKey{name, 1}] = escrow.Resolve
	}
	return c
}

func (s State) revision(name string) int {
	if !slices.Contains(templateNames, name) {
		return 0
	}
	if n, ok := s.TemplateRevisions[name]; ok {
		return n
	}
	return 1
}
func (e *Engine) knows(s State) bool {
	for name, n := range s.TemplateRevisions {
		if n <= 1 || !slices.Contains(templateNames, name) || e.templates[templateKey{name, n}] == nil {
			return false
		}
	}
	for _, name := range templateNames {
		if e.templates[templateKey{name, 1}] == nil {
			return false
		}
	}
	return true
}

// AdvanceTemplate returns a proposed snapshot. A trusted host must serialise this proposal against the same event version
// as a vote. No client command can change the catalogue.
func (e *Engine) AdvanceTemplate(s State, name string, revision int) (State, error) {
	if !e.knows(s) || s.revision(name) == 0 || revision <= s.revision(name) || e.templates[templateKey{name, revision}] == nil {
		return State{}, ErrRefused
	}
	s.TemplateRevisions = maps.Clone(s.TemplateRevisions)
	if s.TemplateRevisions == nil {
		s.TemplateRevisions = map[string]int{}
	}
	s.TemplateRevisions[name] = revision
	s.Items = slices.Clone(s.Items)
	for i, x := range s.Items {
		if x.Status == "open" && x.Plan != nil && x.Plan.Template == name {
			s.Items[i].Status = "superseded"
		}
	}
	s.Revision++
	return s, nil
}

func (e *Engine) resolveRevision(scope string, r book.Request, revision int, prior map[string]book.Plan) (book.Plan, error) {
	fn := e.templates[templateKey{r.Template, revision}]
	if fn == nil || revision < 1 {
		return book.Plan{}, ErrRefused
	}
	p, err := fn(scope, e.directory.Chart(scope), r, prior)
	if err != nil || p.Revision != revision || p.Template != r.Template || p.Scope != scope {
		return book.Plan{}, ErrRefused
	}
	return p, nil
}

// Only invoke the Wasm transition after establishing every positive fact.
// Callers fail closed on a missing export, refusal or unexpected next state.
func (e *Engine) templateStep(ctx context.Context, state, event, facts, next uint64) bool {
	f := e.module.ExportedFunction("template_decide")
	if f == nil {
		return false
	}
	out, err := f.Call(ctx, state, event, facts)
	return err == nil && len(out) == 1 && out[0] == 256+next
}

// The sandbox selects the pinned reference adapter here. Live requests cannot
// choose a resolver or supply a chart.
func originalInstruction(plan book.Plan) book.Request { return escrow.Instruction(plan) }
