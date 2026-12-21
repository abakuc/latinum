package migration

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestDurableReplay(t *testing.T) {
	s, f, p := fixture()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	in := Input{"file:1", s, f, nil}
	raw := func() *bytes.Reader {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.NewReader(b)
	}
	pins := Pin(s, f, nil)
	ctx, cancel := context.WithCancel(context.Background())
	_, err := replay(ctx, dir, "alpha", pins, raw(), func(ctx context.Context, d, n string, b []byte) error {
		err := publish(ctx, d, n, b)
		cancel()
		return err
	})
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != context.Canceled || len(files) != 0 {
		t.Fatal("interrupted stage exposed")
	}
	ctx = context.Background()
	if _, err := Replay(ctx, dir, "beta", pins, raw()); err == nil {
		t.Fatal("tenant")
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := Replay(ctx, dir, "alpha", pins, raw())
			if err != nil || !reflect.DeepEqual(got.Financial, p) {
				t.Error("replay", err)
			}
		}()
	}
	wg.Wait()
	files, _ = filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	in.Business = &Business{"v1", map[string]string{"x": "shop"}, map[string]string{"left": "x"}, nil}
	apply := func() (Result, error) { return Replay(ctx, dir, "alpha", Pin(in.Snapshot, f, in.Business), raw()) }
	got, err := apply()
	if err != nil || !reflect.DeepEqual(got.Financial, p) || len(got.Unmapped) != 1 {
		t.Fatal("business remap", err)
	}
	in.Business.Edges = []Edge{{"x", "missing"}}
	if _, err := apply(); err == nil {
		t.Fatal("orphan edge")
	}
	in.Business = nil
	in.Snapshot.Events[0].Amount = "1"
	if _, err := apply(); err == nil {
		t.Fatal("source overwritten")
	}
	in.Snapshot.Events[0].Amount = "9007199254740993"
	if err := os.WriteFile(files[0], []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(); err == nil {
		t.Fatal("corrupt result")
	}
}
func TestStrictSource(t *testing.T) {
	s, f, _ := fixture()
	b, _ := json.Marshal(Input{"key", s, f, nil})
	for _, bad := range [][]byte{append([]byte(`{"SourceID":"key",`), b[1:]...), append([]byte(`{"balance":"0",`), b[1:]...), append(b, '0'), bytes.Repeat([]byte{' '}, maxBytes+1)} {
		if _, err := Decode(bytes.NewReader(bad)); err == nil {
			t.Fatal("ambiguous source")
		}
	}
}
