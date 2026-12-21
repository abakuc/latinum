package catalogue

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestInstalledReferences(t *testing.T) {
	for _, pkg := range []string{"escrow", "marketplace"} {
		t.Run(pkg, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile("../" + pkg + "/example.yaml")
			if err != nil {
				t.Fatal(err)
			}
			scope := Scope{"tenant", 90001}
			g := Access{scope, true, true, true, true}
			other := g
			other.Scope.Tenant = "another"
			b := Binding{scope, pkg, "1.0.0", Digest(raw)}
			a := Archive{dir}
			if _, _, err := a.Install(Head{}, other, b, raw); err == nil {
				t.Fatal("scope")
			}
			h, s, err := a.Install(Head{}, g, b, raw)
			if err != nil {
				t.Fatal(err)
			}
			a = Archive{dir}
			h2, s2, err := a.Install(h, g, b, raw)
			if err != nil || h2 != h || s2 != s {
				t.Fatal("duplicate")
			}
			d, _ := Parse(raw)
			rel := d.Relationships[0]
			obj := func(id, k string) Object {
				fields := map[string]string{}
				for f := range d.Entities[k].Fields {
					fields[f] = "unpublished"
				}
				return Object{scope, id, k, fields}
			}
			objects := []Object{obj("one", rel.From), obj("two", rel.To)}
			edges := []Edge{{"one", "two"}}
			if _, err := a.View(h, g, s, objects, []Edge{{"two", "one"}}); err == nil {
				t.Fatal("unauthorised relationship")
			}
			v, err := a.View(h, g, s, objects, edges)
			if err != nil || len(v.Navigation) != 3 || len(v.Workflows) != 4 || len(v.Nodes) != 2 || len(v.Edges) != 1 {
				t.Fatal("view", err)
			}
			var html, text strings.Builder
			data, err := json.Marshal(v)
			if err != nil || v.HTML(&html) != nil || v.Text(&text) != nil {
				t.Fatal("render")
			}
			for _, out := range []string{html.String(), text.String(), string(data)} {
				if strings.Contains(out, "unpublished") || !strings.Contains(out, "one") || !strings.Contains(out, "two") {
					t.Fatal("projection")
				}
			}
			request := []byte("instruction")
			vote := VoteReference{s, Digest(request)}
			if !a.Current(h, g, vote, request) || a.Current(h, g, vote, []byte("other")) || a.Current(h, other, vote, request) {
				t.Fatal("vote")
			}
			denied := g
			denied.PackageAllows = false
			reader := g
			reader.Propose = false
			if v, err := a.View(h, reader, s, objects, edges); err != nil || len(v.Workflows) != 0 || a.Current(h, reader, vote, request) {
				t.Fatal("proposal authority")
			}
			for _, grant := range []Access{other, denied} {
				if _, err := a.View(h, grant, s, objects, edges); err == nil || a.Current(h, grant, vote, request) {
					t.Fatal("policy override")
				}
			}
			newer := bytes.Replace(raw, []byte("1.0.0"), []byte("1.1.0"), 1)
			next, selection, err := a.Install(h, g, Binding{scope, pkg, "1.1.0", Digest(newer)}, newer)
			if err != nil || a.Current(next, g, vote, request) || a.Current(h, g, vote, request) {
				t.Fatal("stale vote")
			}
			removed, err := a.Remove(next, g, selection)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.View(removed, g, selection, nil, nil); err == nil {
				t.Fatal("removed")
			}
			if got, err := a.Export(removed, g, b); err != nil || !bytes.Equal(got, raw) {
				t.Fatal("historical resolver")
			}
			if _, err := a.Export(removed, other, b); err == nil {
				t.Fatal("foreign export")
			}
			if err := os.WriteFile(a.file(1), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Export(removed, g, b); err == nil {
				t.Fatal("tampered")
			}
			if err := os.Remove(a.file(1)); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Export(removed, g, b); err == nil {
				t.Fatal("resolver missing")
			}
		})
	}
}
