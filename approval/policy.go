package approval

import (
	"context"
	"strings"
	"sync"

	"github.com/abakuc/latinum/conformance/authority"
	"github.com/abakuc/latinum/internal/asset"
	cedar "github.com/cedar-policy/cedar-go"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

type Engine struct {
	templates     catalogue
	directoryLock sync.Mutex
	directory     Directory
	runtime       wazero.Runtime
	module        api.Module
	policies      *cedar.PolicySet
}

// New creates a single-worker engine. Close it after the last transaction.
func New(ctx context.Context, wasm []byte) (*Engine, error) {
	d, err := Original()
	if err != nil {
		return nil, err
	}
	return NewWithDirectory(ctx, wasm, d)
}
func NewWithDirectory(ctx context.Context, wasm []byte, d Directory) (*Engine, error) {
	if err := d.validate(); err != nil {
		return nil, err
	}
	policies, err := cedar.NewPolicySetFromBytes("transfer.cedar", []byte(authority.Transfer()))
	if err != nil {
		return nil, err
	}
	r := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigInterpreter())
	m, err := r.Instantiate(ctx, wasm)
	if err != nil {
		r.Close(ctx)
		return nil, err
	}
	if m.ExportedFunction("quorum") == nil || m.ExportedFunction("exposure") == nil || m.ExportedFunction("quorum7") == nil || m.ExportedFunction("exposure7") == nil {
		r.Close(ctx)
		return nil, ErrRefused
	}
	return &Engine{templates: published(), directory: d, runtime: r, module: m, policies: policies}, nil
}
func (e *Engine) Close(ctx context.Context) error { return e.runtime.Close(ctx) }

func (e *Engine) decision(ctx context.Context, scope, fn string, args ...uint64) int32 {
	switch asset.For(scope).Scale {
	case 7:
		fn += "7"
	case 2:
	default:
		return -1
	}
	out, err := e.module.ExportedFunction(fn).Call(ctx, args...)
	if err != nil || len(out) != 1 {
		return -1
	}
	return int32(out[0])
}

func (e *Engine) spent(ctx context.Context, s State, now int64) int32 {
	var total int32
	for _, c := range s.Charges {
		total = e.decision(ctx, s.Scope, "exposure", uint64(total), uint64(c.Amount), uint64(c.At), uint64(now))
		if total < 0 {
			return -1
		}
	}
	return total
}

func (e *Engine) permit(scope, person, action string, x Item) bool {
	tenant, ledger, _ := strings.Cut(scope, "/")
	uid := func(kind, id string) cedar.EntityUID {
		return cedar.NewEntityUID(cedar.EntityType("Latinum::"+kind), cedar.String(id))
	}
	actor, instruction := uid("Actor", person), uid("Instruction", x.Seal)
	entities := cedar.EntityMap{
		actor: {UID: actor, Attributes: cedar.NewRecord(cedar.RecordMap{
			"tenant": cedar.String(tenant), "ledger": cedar.String(ledger), "human": cedar.True,
			"maker": cedar.Boolean(e.directory.role(scope, person) == "maker"), "checker": cedar.Boolean(e.directory.role(scope, person) == "reviewer"),
		})},
		instruction: {UID: instruction, Attributes: cedar.NewRecord(cedar.RecordMap{
			"tenant": cedar.String(tenant), "ledger": cedar.String(ledger), "author": uid("Actor", x.Maker),
		})},
	}
	// Only called after current generation and command-bound step-up verification.
	decision, diag := cedar.Authorize(e.policies, entities, cedar.Request{
		Principal: actor, Action: uid("Action", action), Resource: instruction,
		Context: cedar.NewRecord(cedar.RecordMap{"current": cedar.True, "steppedUp": cedar.True}),
	})
	return decision == cedar.Allow && len(diag.Errors) == 0
}
