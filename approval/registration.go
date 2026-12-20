package approval

import "context"

// Registration authority is distinct from ordinary workspace administration.
func (d Directory) Registrar(scope, person string) bool {
	for _, w := range d.Workspaces {
		if w.Scope == scope {
			return w.Registrar && d.role(scope, person) == "admin"
		}
	}
	return false
}

// CheckDirectory serialises only calls to the shared Wasm function.
func (e *Engine) CheckDirectory(ctx context.Context, state, event, next uint64) bool {
	e.directoryLock.Lock()
	defer e.directoryLock.Unlock()
	f := e.module.ExportedFunction("directory_decide")
	if f == nil {
		return false
	}
	result, err := f.Call(ctx, state, event, 1)
	return err == nil && len(result) == 1 && result[0] == 256+next
}
