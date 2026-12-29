package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIntentRecovery(t *testing.T) {
	dir := t.TempDir()
	for i, data := range []string{"original", "original", "replacement"} {
		send, err := intent(dir, "credit", []byte(data))
		if send != (i == 0) || (err != nil) != (i == 2) {
			t.Fatal(i, send, err)
		}
	}
	if err := os.Truncate(filepath.Join(dir, "credit"), 0); err != nil {
		t.Fatal(err)
	}
	if send, err := intent(dir, "credit", []byte("original")); send || err == nil {
		t.Fatal("truncated intent recovered")
	}
}
