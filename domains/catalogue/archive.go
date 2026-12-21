package catalogue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// An Archive is a bounded archive for one operator. The trusted host retains
// Head separately and supplies it on every read and amendment.
type Archive struct{ Directory string }
type Head struct {
	Count  int
	Digest string
}
type change struct {
	Previous   Head
	Selection  Selection
	Definition []byte // nil records a removal
}
type Access struct {
	Scope                 Scope
	Manage, Read, Propose bool
	PackageAllows         bool
}

func (a Archive) file(n int) string { return filepath.Join(a.Directory, fmt.Sprintf("%04d.entry", n)) }
func (a Archive) recover(want Head) (*Registry, error) {
	info, err := os.Lstat(a.Directory)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || want.Count < 0 || want.Count > 128 {
		return nil, invalid
	}
	files, err := os.ReadDir(a.Directory)
	if err != nil {
		return nil, err
	}
	count := 0
	for _, file := range files {
		if strings.HasSuffix(file.Name(), ".entry") {
			count++
		}
	}
	if count != want.Count {
		return nil, invalid
	}
	r := new(Registry)
	h := Head{}
	for i := 1; i <= count; i++ {
		name := a.file(i)
		info, err := os.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
			return nil, invalid
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		var c change
		if json.Unmarshal(data, &c) != nil || c.Previous != h {
			return nil, invalid
		}
		canonical, err := json.Marshal(c)
		if err != nil || !bytes.Equal(data, canonical) {
			return nil, invalid
		}
		s := c.Selection
		if c.Definition == nil {
			if r.Remove(s.Scope, s, true) != nil {
				return nil, invalid
			}
		} else {
			got, err := r.Install(s.Binding, c.Definition, true)
			if err != nil || got != s {
				return nil, invalid
			}
		}
		h = Head{i, Digest(data)}
	}
	if h != want {
		return nil, invalid
	}
	return r, nil
}
func (a Archive) append(c change) (Head, error) {
	if c.Previous.Count >= 128 {
		return Head{}, invalid
	}
	data, err := json.Marshal(c)
	if err != nil || len(data) > 65536 {
		return Head{}, invalid
	}
	h := Head{c.Previous.Count + 1, Digest(data)}
	f, err := os.CreateTemp(a.Directory, ".staging-")
	if err != nil {
		return Head{}, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closed := f.Close()
	if err != nil {
		return Head{}, err
	}
	if closed != nil {
		return Head{}, closed
	}
	if err = os.Link(f.Name(), a.file(h.Count)); err != nil {
		return Head{}, err
	}
	// The link is visible. Return its candidate head on uncertain durability
	// so an operator can check that exact revision before accepting it.
	dir, err := os.Open(a.Directory)
	if err != nil {
		return h, err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return h, err
	}
	_, err = a.recover(h)
	return h, err
}
func (a Archive) Install(h Head, g Access, b Binding, raw []byte) (Head, Selection, error) {
	if !g.Manage || g.Scope != b.Scope {
		return Head{}, Selection{}, invalid
	}
	r, err := a.recover(h)
	if err != nil {
		return Head{}, Selection{}, err
	}
	old := r.generation
	s, err := r.Install(b, raw, true)
	if err != nil {
		return Head{}, Selection{}, err
	}
	if s.Generation <= old {
		return h, s, nil
	}
	next, err := a.append(change{h, s, raw})
	return next, s, err
}
func (a Archive) Remove(h Head, g Access, s Selection) (Head, error) {
	if !g.Manage || g.Scope != s.Scope {
		return Head{}, invalid
	}
	r, err := a.recover(h)
	if err != nil || r.Remove(g.Scope, s, true) != nil {
		return Head{}, invalid
	}
	return a.append(change{h, s, nil})
}
func (a Archive) Export(h Head, g Access, b Binding) ([]byte, error) {
	if !g.Manage || g.Scope != b.Scope {
		return nil, invalid
	}
	r, err := a.recover(h)
	if err != nil {
		return nil, err
	}
	return r.Export(g.Scope, b, true)
}

// A vote reference is never an authorisation. The financial host checks
// identity, policy and all signatures separately before committing.
type VoteReference struct {
	Selection   Selection
	Instruction string
}

func (a Archive) Current(h Head, g Access, v VoteReference, instruction []byte) bool {
	if !g.Propose || !g.PackageAllows || g.Scope != v.Selection.Scope || len(instruction) == 0 || Digest(instruction) != v.Instruction {
		return false
	}
	r, err := a.recover(h)
	if err != nil {
		return false
	}
	_, err = r.Project(g.Scope, v.Selection, true, true, nil, nil)
	return err == nil
}
