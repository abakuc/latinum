package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/tetratelabs/wazero"
)

// Keep the reviewed trace expectations independent of the decision core.
// Unlike the raw finite-row comparison this drives the public decide entry
// point, carrying its complete result forward between calls.
func TestWasmTraces(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("set LATINUM_WASM to the built decision module")
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	mod := must(rt.Instantiate(ctx, must(os.ReadFile(path))))
	decide := mod.ExportedFunction("decide")
	models := map[string]struct {
		id     uint64
		events []string
		stages []string
		arity  []int
	}{
		"submission": {0, []string{"Reserve", "Submit", "Retry", "Confirm", "Decline"}, []string{"fresh", "reserved", "uncertain", "posted", "rejected"}, []int{1, 1, 1, 1, 1}},
		"delivery":   {1, []string{"Receive", "Commit", "Redeliver", "Acknowledge", "Replay"}, []string{"waiting", "received", "committed", "acknowledged"}, []int{1, 2, 1, 1, 1}},
		"isolation":  {2, []string{"Prepare", "Launch", "Stop"}, []string{"offline", "prepared", "running"}, []int{2, 1, 0}},
	}
	var traces []struct {
		Model string
		Steps [][]any
	}
	raw := must(os.ReadFile("../../conformance/traces.json"))
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != "24ca50bba05c407419b057dcc78361af6c5388a1442662b8182acca87efe4a2c" {
		t.Fatal("unreviewed trace bytes")
	}
	if err := json.Unmarshal(raw, &traces); err != nil {
		t.Fatal(err)
	}
	for i, trace := range traces {
		t.Run(fmt.Sprintf("%d-%s", i, trace.Model), func(t *testing.T) {
			m, ok := models[trace.Model]
			if !ok {
				t.Fatal("unknown model")
			}
			var state uint64
			for j, step := range trace.Steps {
				event := slices.Index(m.events, step[0].(string))
				if event < 0 || len(step) != m.arity[event]+3 {
					t.Fatalf("invalid step %d", j)
				}
				var facts uint64
				for bit, input := range step[1 : len(step)-2] {
					switch input {
					case "yes":
						facts |= 1 << bit
					case "no":
					default:
						t.Fatalf("bad input %v", input)
					}
				}
				accepted := step[len(step)-2].(bool)
				stage := slices.Index(m.stages, step[len(step)-1].(string))
				out := must(decide.Call(ctx, m.id, state, uint64(event), facts))
				if len(out) != 1 || out[0] > 511 || (out[0]&256 != 0) != accepted || int((out[0]&255)>>3) != stage || (!accepted && out[0] != state) {
					t.Fatalf("step %d %v from %d returned %v", j, step, state, out)
				}
				state = out[0] & 255
			}
		})
	}
}
