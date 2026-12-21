// Package catalogue checks customer definitions. It has no financial writer.
package catalogue

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sync"

	"go.yaml.in/yaml/v3"
)

var invalid = errors.New("invalid package or binding")
var ident = regexp.MustCompile("^[a-z][a-z0-9-]{0,62}$")
var version = regexp.MustCompile("^(0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})$")

type Field struct {
	Type     string
	Required bool
}
type Entity struct{ Fields map[string]Field }
type Relation struct{ From, To, Cardinality string }
type Template struct{ Name, Entity string }
type Definition struct {
	APIVersion    string `yaml:"apiVersion"`
	Kind          string
	Metadata      struct{ Name, Version string }
	Entities      map[string]Entity
	Relationships []Relation
	Templates     []Template `yaml:"accountTemplates"`
}

func Digest(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }
func bounded(n *yaml.Node, depth int) bool {
	if depth > 10 || n.Anchor != "" || n.Alias != nil || n.Style&yaml.TaggedStyle != 0 || len(n.Content) > 256 {
		return false
	}
	if n.Kind == yaml.ScalarNode && (len(n.Value) > 128 || (n.ShortTag() != "!!str" && n.ShortTag() != "!!bool")) {
		return false
	}
	for _, child := range n.Content {
		if !bounded(child, depth+1) {
			return false
		}
	}
	return true
}
func Parse(raw []byte) (Definition, error) {
	var d Definition
	var node yaml.Node
	if len(raw) > 32768 || yaml.Unmarshal(raw, &node) != nil || !bounded(&node, 0) {
		return Definition{}, invalid
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if decoder.Decode(&d) != nil || decoder.Decode(&node) != io.EOF || d.APIVersion != "latinum/v1" || d.Kind != "DomainPackage" || !ident.MatchString(d.Metadata.Name) || !version.MatchString(d.Metadata.Version) || d.Entities == nil {
		return Definition{}, invalid
	}
	for k, e := range d.Entities {
		if !ident.MatchString(k) {
			return Definition{}, invalid
		}
		for f, v := range e.Fields {
			if !ident.MatchString(f) || v.Type != "string" {
				return Definition{}, invalid
			}
		}
	}
	seen := map[[2]string]bool{}
	for _, r := range d.Relationships {
		_, a := d.Entities[r.From]
		_, b := d.Entities[r.To]
		pair := [2]string{r.From, r.To}
		if !a || !b || seen[pair] {
			return Definition{}, invalid
		}
		switch r.Cardinality {
		case "one-to-one", "one-to-many", "many-to-one", "many-to-many":
		default:
			return Definition{}, invalid
		}
		seen[pair] = true
	}
	names := map[string]bool{}
	for _, t := range d.Templates {
		if _, ok := d.Entities[t.Entity]; !ok || !ident.MatchString(t.Name) || names[t.Name] {
			return Definition{}, invalid
		}
		names[t.Name] = true
	}
	return d, nil
}

type Scope struct {
	Tenant string
	Ledger uint32
}
type Object struct {
	Scope    Scope
	ID, Kind string
	Fields   map[string]string
}
type Edge struct{ From, To string }

func (d Definition) Validate(scope Scope, objects []Object, edges []Edge) error {
	if scope.Tenant == "" || scope.Ledger == 0 || len(objects) > 1024 || len(edges) > 4096 {
		return invalid
	}
	kinds := map[string]string{}
	for _, o := range objects {
		def, ok := d.Entities[o.Kind]
		if !ok || o.Scope != scope || !ident.MatchString(o.ID) || kinds[o.ID] != "" {
			return invalid
		}
		for f, v := range o.Fields {
			if _, ok := def.Fields[f]; !ok || len(v) > 256 {
				return invalid
			}
		}
		for f, v := range def.Fields {
			if v.Required && o.Fields[f] == "" {
				return invalid
			}
		}
		kinds[o.ID] = o.Kind
	}
	rules := map[[2]string]string{}
	for _, r := range d.Relationships {
		rules[[2]string{r.From, r.To}] = r.Cardinality
	}
	used := map[Edge]bool{}
	outgoing, incoming := map[[2]string]bool{}, map[[2]string]bool{}
	for _, e := range edges {
		a, b := kinds[e.From], kinds[e.To]
		rule := rules[[2]string{a, b}]
		out, in := [2]string{e.From, b}, [2]string{a, e.To}
		if rule == "" || used[e] || ((rule == "one-to-one" || rule == "many-to-one") && outgoing[out]) || ((rule == "one-to-one" || rule == "one-to-many") && incoming[in]) {
			return invalid
		}
		used[e] = true
		outgoing[out] = true
		incoming[in] = true
	}
	return nil
}

// Binding comes from the trusted operator. Generation prevents stale previews
// from becoming current again after removal and reinstall of identical bytes.
type Binding struct {
	Scope                 Scope
	Name, Version, Digest string
}
type Selection struct {
	Binding
	Generation uint64
}
type slot struct {
	Scope
	Name string
}
type revision struct {
	slot
	Version string
}
type Registry struct {
	mu         sync.Mutex
	history    map[revision][]byte
	active     map[slot]Selection
	generation uint64
}

func (r *Registry) Install(b Binding, raw []byte, authorised bool) (Selection, error) {
	if !authorised || b.Scope.Tenant == "" || b.Scope.Ledger == 0 || len(raw) > 32768 || Digest(raw) != b.Digest {
		return Selection{}, invalid
	}
	d, err := Parse(raw)
	if err != nil || d.Metadata.Name != b.Name || d.Metadata.Version != b.Version {
		return Selection{}, invalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.history == nil {
		r.history = map[revision][]byte{}
		r.active = map[slot]Selection{}
	}
	k := slot{b.Scope, b.Name}
	v := revision{k, b.Version}
	if old, ok := r.history[v]; ok && !bytes.Equal(old, raw) {
		return Selection{}, invalid
	}
	if s, ok := r.active[k]; ok && s.Binding == b {
		return s, nil
	}
	r.generation++
	s := Selection{b, r.generation}
	r.active[k] = s
	r.history[v] = bytes.Clone(raw)
	return s, nil
}
func (r *Registry) Export(scope Scope, b Binding, authorised bool) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, ok := r.history[revision{slot{scope, b.Name}, b.Version}]
	if !ok || !authorised || scope != b.Scope || Digest(raw) != b.Digest {
		return nil, invalid
	}
	return bytes.Clone(raw), nil
}
func (r *Registry) Remove(scope Scope, s Selection, authorised bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := slot{scope, s.Name}
	if !authorised || scope != s.Scope || s.Generation == 0 || r.active[k] != s || Digest(r.history[revision{k, s.Version}]) != s.Digest {
		return invalid
	}
	delete(r.active, k)
	return nil
}

// Project returns only proposals. No permission is inferred from the graph.
func (r *Registry) Project(scope Scope, s Selection, platformAllows, packageAllows bool, objects []Object, edges []Edge) ([]Template, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := slot{scope, s.Name}
	if !platformAllows || !packageAllows || scope != s.Scope || s.Generation == 0 || r.active[k] != s {
		return nil, invalid
	}
	raw := r.history[revision{k, s.Version}]
	d, err := Parse(raw)
	if err != nil || Digest(raw) != s.Digest || d.Validate(scope, objects, edges) != nil {
		return nil, invalid
	}
	return d.Templates, nil
}
