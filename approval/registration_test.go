package approval

import (
	"bufio"
	"fmt"
	"os"
	"testing"
)

// Exercise the Wasm ABI with the same interpreter used for approval.
// The tenant console CI job supplies the freshly compiled module.
func TestDirectoryDecisionWasm(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("build decisions first")
	}
	wasm, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	engine, err := New(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.runtime.Close(ctx)
	decide := engine.module.ExportedFunction("directory_decide")
	if decide == nil {
		t.Fatal("missing directory_decide")
	}
	f, err := os.Open("../core/tests/directory.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows := bufio.NewScanner(f)
	count := 0
	for rows.Scan() {
		var state, event, fact uint64
		var want int32
		if _, err := fmt.Sscan(rows.Text(), &state, &event, &fact, &want); err != nil {
			t.Fatal(err)
		}
		switch state {
		case 0, 9, 19, 31:
		default:
			want = -1
		}
		got, err := decide.Call(ctx, state, event, fact)
		if err != nil || len(got) != 1 || int32(got[0]) != want {
			t.Fatalf("%s: got %v, %v, want %d", rows.Text(), got, err, want)
		}
		count++
	}
	if rows.Err() != nil || count != 256 {
		t.Fatalf("read %d rows: %v", count, rows.Err())
	}
}

func TestRegistrationPermission(t *testing.T) {
	d, err := Original()
	if err != nil {
		t.Fatal(err)
	}
	w := &d.Workspaces[0]
	admin := w.Members[0].ID
	w.Registrar = true
	if d.validate() == nil {
		t.Fatal("legacy scope")
	}
	w.Scope = "north/gbp7"
	w.Registrar = false
	if d.Registrar(w.Scope, admin) {
		t.Fatal("implicit authority")
	}
	w.Registrar = true
	if d.validate() != nil || !d.Registrar(w.Scope, admin) || d.Registrar(w.Scope, w.Members[2].ID) || d.Registrar(d.Workspaces[1].Scope, admin) {
		t.Fatal("registrar scope")
	}
	w.Members[0].Role = "reviewer"
	if d.Registrar(w.Scope, admin) {
		t.Fatal("role change")
	}
	w.Members[0].Role = "admin"
	d.Workspaces[1].Scope = "north/eur7"
	d.Workspaces[1].Registrar = true
	if d.validate() == nil {
		t.Fatal("multiple registrars")
	}
}
