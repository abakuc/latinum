package approval

import (
	"context"
	"time"
)

// Passkeys accepts Alcove's native BeginStepUp and FinishStepUp methods directly.
// Options and Grant remain host types. FinishStepUp must consume the ceremony
// once, check the session and browser binding, and rotate the session.
type Passkeys[Options, Grant any] interface {
	BeginStepUp(context.Context, string, string) (string, Options, error)
	FinishStepUp(context.Context, string, string, string, []byte) (Grant, error)
}

// Store returns an empty Initial snapshot for a new scope. Commit must
// atomically persist the entire next version only if previous is still current.
type Store interface {
	Load(ctx context.Context, scope string) (State, error)
	Commit(ctx context.Context, previous int64, next State) error
}

// Service is constructed by the trusted server. Resolve must derive current
// scoped grants and provider test evidence from server data and the verified
// identity. Do not accept roles or evidence from clients.
type Service[Options, Grant any] struct {
	Engine   *Engine
	Identity Passkeys[Options, Grant]
	Store    Store
	Resolve  func(context.Context, Grant, State, Command) (Actor, Evidence, error)
}

// Request binds a server-resolved actor and the exact reviewed snapshot to
// one command. A changed revision requires a fresh ceremony.
type Request struct {
	Actor    Actor
	Revision int64
	Command  Command
}

func (r Request) binding(browser string) string { return digest("latinum/approval/v1", browser, r) }

func (s Service[O, G]) Begin(ctx context.Context, token, browser string, r Request) (string, O, error) {
	var empty O
	if len(browser) < 32 || token == "" {
		return "", empty, ErrRefused
	}
	state, err := s.Store.Load(ctx, r.Actor.Scope)
	if err != nil {
		return "", empty, err
	}
	if state.Revision != r.Revision || !state.current(s.Engine.directory, r.Actor, time.Now().UnixMilli()) {
		return "", empty, ErrRefused
	}
	return s.Identity.BeginStepUp(ctx, token, r.binding(browser))
}

// Finish returns the rotated session even on a subsequent storage error.
// Never expose the grant to a client. Re-read the scope on ambiguous commits.
func (s Service[O, G]) Finish(ctx context.Context, token, browser, id string, r Request, response []byte) (G, error) {
	var empty G
	if len(browser) < 32 || token == "" || id == "" {
		return empty, ErrRefused
	}
	grant, err := s.Identity.FinishStepUp(ctx, token, id, r.binding(browser), response)
	if err != nil {
		return empty, err
	}
	state, err := s.Store.Load(ctx, r.Actor.Scope)
	if err != nil {
		return grant, err
	}
	if state.Revision != r.Revision {
		return grant, ErrRefused
	}
	actor, proof, err := s.Resolve(ctx, grant, state, r.Command)
	if err != nil || actor != r.Actor {
		return grant, ErrRefused
	}
	next, err := s.Engine.Transition(ctx, state, actor, r.Command, time.Now().UnixMilli(), proof)
	if err != nil || next.Revision == state.Revision {
		return grant, err
	}
	return grant, s.Store.Commit(ctx, state.Revision, next)
}
