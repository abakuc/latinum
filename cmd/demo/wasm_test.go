package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/tetratelabs/wazero"
)

func TestWasmCorpus(t *testing.T) {
	path := os.Getenv("LATINUM_WASM")
	if path == "" {
		t.Skip("set LATINUM_WASM to the built decision module")
	}
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	mod := must(rt.Instantiate(ctx, must(os.ReadFile(path))))
	input := must(os.Open("../../core/tests/transitions.txt"))
	defer input.Close()
	rows := bufio.NewScanner(input)
	count := 0
	for rows.Scan() {
		var m, s, e, f, w uint64
		if n, err := fmt.Sscan(rows.Text(), &m, &s, &e, &f, &w); err != nil || n != 5 {
			t.Fatal(rows.Text())
		}
		got := must(mod.ExportedFunction("transition").Call(ctx, m, s, e, f))
		if len(got) != 1 || got[0] != w {
			t.Fatalf("row %d: %s got %v", count, rows.Text(), got)
		}
		count++
	}
	if err := rows.Err(); err != nil || count != 952 {
		t.Fatal(count, err)
	}
}
