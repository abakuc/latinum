package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInventories(t *testing.T) {
	for name, pin := range map[string]string{
		"inputs.sha256": "52d00f2dbd66a152acf9bf2c3be37bfe271ce90d2572b47374f4a66d6927f6ce",
		"repair.sha256": "7ac9092346916babe321df44ca9b3a8a7095126e9e5b954a0057b9032fa706d8",
	} {
		list, err := inventories.ReadFile(name)
		if err != nil || digest(list) != pin {
			t.Fatalf("%s differs from pinned index", name)
		}
	}
	if err := packet(t.TempDir(), nil); err == nil || !strings.Contains(err.Error(), "24 missing inputs") {
		t.Fatalf("expected two inventories and 22 files: %v", err)
	}
	if err := packet(t.TempDir(), func(string, string) ([]byte, error) { return []byte("other"), nil }); err == nil || !strings.Contains(err.Error(), "wrong source") {
		t.Fatal(err)
	}
}

func TestTransport(t *testing.T) {
	for _, change := range []string{"none", "missing", "changed", "substitution", "extra", "symlink"} {
		t.Run(change, func(t *testing.T) {
			root := t.TempDir()
			put := func(name, data string) {
				if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			put("list", "index")
			switch change {
			case "symlink":
				if err := os.Symlink("list", filepath.Join(root, "file")); err != nil {
					t.Fatal(err)
				}
			case "missing":
			case "changed":
				put("file", "index!")
			case "substitution":
				put("list", "new")
				put("file", "new")
			case "extra":
				put("file", "index")
				put("other", "index")
			default:
				put("file", "index")
			}
			err := check(root, map[string]string{"list": digest([]byte("index")), "file": digest([]byte("index"))})
			if (err == nil) != (change == "none") {
				t.Fatalf("unexpected verification result: %v", err)
			}
		})
	}
}

func TestMissingReviewInputs(t *testing.T) {
	const proof = "9361b961991306ef1d0b86d860b81d23bf634578/proofs/local-verification-manifest.json"
	const spec = "da2ec7562c4e15ec09f2050507528c5bcff5321c/specs/submission.allium"
	for _, tc := range []struct {
		missing []string
		want    string
	}{
		{[]string{spec}, "1 missing input: " + spec},
		{[]string{proof}, "1 missing input: " + proof},
		{[]string{spec, proof}, "2 missing inputs: " + proof + ", " + spec},
	} {
		root := t.TempDir()
		files := map[string]string{spec: digest([]byte("spec")), proof: digest([]byte("proof"))}
		for path, data := range map[string]string{spec: "spec", proof: "proof"} {
			if slices.Contains(tc.missing, path) {
				continue
			}
			target := filepath.Join(root, path)
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := check(root, files); err == nil || err.Error() != tc.want {
			t.Fatalf("wanted %q, got %v", tc.want, err)
		}
	}
}
