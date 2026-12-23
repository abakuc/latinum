// Command m3-review exports public, synthetic review inputs from local Git objects.
// It never runs either candidate or issues an assurance verdict.
package main

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

//go:embed inputs.sha256 repair.sha256
var inventories embed.FS

var entry = regexp.MustCompile(`^([a-f0-9]{64})  ([a-f0-9]{40})/([a-zA-Z0-9_./-]+)$`)

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func gitBlob(commit, path string) ([]byte, error) {
	cmd := exec.Command("git", "--no-replace-objects", "cat-file", "blob", commit+":"+path)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=")
	return cmd.Output()
}

// Populate a fresh private directory, then verify the stored bytes. The
// caller supplies no filenames. Inventory replacement is checked on readback.
func packet(root string, source func(string, string) ([]byte, error)) error {
	want := map[string]string{}
	for _, name := range []string{"inputs.sha256", "repair.sha256"} {
		list, err := inventories.ReadFile(name)
		if err != nil {
			return err
		}
		want[name] = digest(list)
		if source != nil {
			if err := os.WriteFile(filepath.Join(root, name), list, 0600); err != nil {
				return err
			}
		}
		for line := range strings.Lines(string(list)) {
			m := entry.FindStringSubmatch(strings.TrimSuffix(line, "\n"))
			if m == nil || !fs.ValidPath(m[3]) {
				return fmt.Errorf("invalid entry in %s", name)
			}
			key := m[2] + "/" + m[3]
			if _, ok := want[key]; ok {
				return fmt.Errorf("repeated input %s", key)
			}
			want[key] = m[1]
			if source == nil {
				continue
			}
			body, err := source(m[2], m[3])
			if err != nil {
				return fmt.Errorf("need local blob %s: %w", key, err)
			}
			if digest(body) != m[1] {
				return fmt.Errorf("wrong source %s", key)
			}
			file := filepath.Join(root, key)
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				return err
			}
			if err := os.WriteFile(file, body, 0600); err != nil {
				return err
			}
		}
	}
	return check(root, want)
}

func check(root string, want map[string]string) error {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		key, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		key = filepath.ToSlash(key)
		expected, ok := want[key]
		if !ok || !d.Type().IsRegular() {
			return fmt.Errorf("unexpected input %s", key)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 4<<20))
		if err != nil {
			return err
		}
		if len(b) >= 4<<20 || digest(b) != expected {
			return fmt.Errorf("changed input %s", key)
		}
		delete(want, key)
		return nil
	})
	if err != nil {
		return err
	}
	if len(want) != 0 {
		missing := slices.Sorted(maps.Keys(want))
		if len(missing) == 1 {
			return fmt.Errorf("1 missing input: %s", missing[0])
		}
		return fmt.Errorf("%d missing inputs: %s", len(missing), strings.Join(missing, ", "))
	}
	return nil
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "export":
		root, err := os.MkdirTemp("", "latinum-review-")
		if err != nil {
			return err
		}
		if err := packet(root, gitBlob); err != nil {
			os.RemoveAll(root)
			return err
		}
		fmt.Println(root)
	case len(args) == 2 && args[0] == "verify":
		if err := packet(args[1], nil); err != nil {
			return err
		}
		fmt.Println("Review inputs matched. No financial effects observed.")
	default:
		return fmt.Errorf("usage: m3-review export | verify DIRECTORY")
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
