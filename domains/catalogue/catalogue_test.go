package catalogue

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestReferences(t *testing.T) {
	for _, pkg := range []string{"escrow", "marketplace"} {
		t.Run(pkg, func(t *testing.T) {
			data, err := os.ReadFile("../" + pkg + "/example.yaml")
			if err != nil {
				t.Fatal(err)
			}
			scope := Scope{"alpha", 80001}
			other := Scope{"beta", 80001}
			b := Binding{scope, pkg, "1.0.0", Digest(data)}
			var r Registry
			if _, err := r.Install(b, data, false); err == nil {
				t.Fatal("permission")
			}
			bad := b
			bad.Digest = "changed"
			if _, err := r.Install(bad, data, true); err == nil {
				t.Fatal("digest")
			}
			s, err := r.Install(b, data, true)
			if err != nil {
				t.Fatal(err)
			}
			d, err := Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			obj := func(k, id string) Object {
				fields := map[string]string{}
				for key := range d.Entities[k].Fields {
					fields[key] = "sample"
				}
				return Object{scope, id, k, fields}
			}
			a := d.Relationships[0]
			items := []Object{obj(a.From, "x"), obj(a.To, "y"), obj(a.From, "z")}
			edges := []Edge{{"x", "y"}}
			if templates, err := r.Project(scope, s, true, true, items, edges); err != nil || len(templates) != 4 {
				t.Fatal(err)
			}
			for _, flags := range [][2]bool{{false, true}, {true, false}} {
				if _, err := r.Project(scope, s, flags[0], flags[1], items, edges); err == nil {
					t.Fatal("permission")
				}
			}
			if _, err := r.Project(other, s, true, true, nil, nil); err == nil {
				t.Fatal("tenant")
			}
			if d.Validate(scope, items, append(edges, Edge{"z", "y"})) == nil || d.Validate(scope, items, []Edge{{"x", "missing"}}) == nil {
				t.Fatal("edge")
			}
			items[0].Scope = other
			if d.Validate(scope, items, edges) == nil {
				t.Fatal("foreign edge")
			}
			newer := bytes.Replace(data, []byte("1.0.0"), []byte("1.1.0"), 1)
			b2 := Binding{scope, pkg, "1.1.0", Digest(newer)}
			s2, err := r.Install(b2, newer, true)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Project(scope, s, true, true, nil, nil); err == nil {
				t.Fatal("stale")
			}
			if r.Remove(scope, s, true) == nil || r.Remove(scope, s2, true) != nil {
				t.Fatal("remove")
			}
			if _, err := r.Project(scope, s2, true, true, nil, nil); err == nil {
				t.Fatal("removed")
			}
			if _, err := r.Export(other, b, true); err == nil {
				t.Fatal("foreign export")
			}
			raw, err := r.Export(scope, b, true)
			if err != nil || !bytes.Equal(data, raw) {
				t.Fatal("lost history")
			}
			raw[0] = '!'
			if _, err := r.Export(scope, b, true); err != nil {
				t.Fatal("mutable history")
			}
			changed := append(data, '\n')
			b.Digest = Digest(changed)
			if _, err := r.Install(b, changed, true); err == nil {
				t.Fatal("revision rewritten")
			}
		})
	}
}
func TestGraph(t *testing.T) {
	const header = "apiVersion: latinum/v1\nkind: DomainPackage\nmetadata: {name: graph, version: 1.0.0}\n"
	for _, body := range []string{"entities: {}", "entities: {node: {}}"} {
		if _, err := Parse([]byte(header + body)); err != nil {
			t.Fatal(err)
		}
	}
	const graph = "entities: {node: {fields: {label: {type: string, required: true}}}}\nrelationships: [{from: node, to: node, cardinality: many-to-many}]\n"
	d, err := Parse([]byte(header + graph))
	if err != nil {
		t.Fatal(err)
	}
	s := Scope{"alpha", 8}
	items := []Object{{s, "x", "node", map[string]string{"label": "X"}}, {s, "y", "node", map[string]string{"label": "Y"}}}
	if d.Validate(s, items, []Edge{{"x", "y"}, {"y", "x"}, {"x", "x"}}) != nil {
		t.Fatal("graph")
	}
	items[0].Fields = nil
	if d.Validate(s, items, nil) == nil {
		t.Fatal("missing required")
	}
	for _, body := range []string{graph + "run: test", graph + "entities: {}", strings.Replace(graph, "string", "script", 1), strings.Replace(graph, "to: node", "to: absent", 1), graph + "---\n{}", graph + "accountTemplates: [{name: a, entity: missing}]", "entities: {a: &a {}, b: *a}", "entities: {a: !code {}}"} {
		if _, err := Parse([]byte(header + body)); err == nil {
			t.Fatal(body)
		}
	}
}
