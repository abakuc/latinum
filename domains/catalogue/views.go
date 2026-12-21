package catalogue

import (
	"fmt"
	"html/template"
	"io"
	"slices"
	"strings"
)

type Section struct {
	Kind, Label string
	Count       int
}
type Node struct{ ID, Kind string }
type View struct {
	Name, Version string
	Navigation    []Section
	Workflows     []Template
	Nodes         []Node
	Edges         []Edge
}

// Views include identifiers but never object fields or authorisation inputs.
// The calling host supplies only objects already visible to this principal.
func (a Archive) View(h Head, g Access, s Selection, objects []Object, edges []Edge) (View, error) {
	if !g.Read || !g.PackageAllows || g.Scope != s.Scope {
		return View{}, invalid
	}
	r, err := a.recover(h)
	if err != nil {
		return View{}, err
	}
	templates, err := r.Project(g.Scope, s, g.Read, g.PackageAllows, objects, edges)
	if err != nil {
		return View{}, err
	}
	raw, err := r.Export(g.Scope, s.Binding, true)
	if err != nil {
		return View{}, err
	}
	d, err := Parse(raw)
	if err != nil {
		return View{}, err
	}
	v := View{Name: s.Name, Version: s.Version, Edges: slices.Clone(edges)}
	if g.Propose {
		v.Workflows = templates
	}
	counts := map[string]int{}
	for _, o := range objects {
		counts[o.Kind]++
		v.Nodes = append(v.Nodes, Node{o.ID, o.Kind})
	}
	for k := range d.Entities {
		label := strings.ToUpper(k[:1]) + strings.ReplaceAll(k[1:], "-", " ")
		v.Navigation = append(v.Navigation, Section{k, label, counts[k]})
	}
	slices.SortFunc(v.Navigation, func(a, b Section) int { return strings.Compare(a.Kind, b.Kind) })
	return v, nil
}

var panel = template.Must(template.New("domain").Parse(`<section aria-label="Customer domain">
<h2>{{.Name}} {{.Version}}</h2><nav aria-label="Entity types">{{range .Navigation}}<a href="#domain-{{.Kind}}">{{.Label}} ({{.Count}})</a> {{end}}</nav>
{{range $item := .Navigation}}<h3 id="domain-{{.Kind}}">{{.Label}}</h3><ul>{{range $.Nodes}}{{if eq .Kind $item.Kind}}<li>{{.ID}}</li>{{end}}{{end}}</ul>{{end}}
{{if .Workflows}}<h3>Account proposals</h3><ul>{{range .Workflows}}<li>{{.Entity}} · {{.Name}}</li>{{end}}</ul>{{end}}
{{if .Edges}}<h3>Relationships</h3><ul>{{range .Edges}}<li>{{.From}} → {{.To}}</li>{{end}}</ul>{{end}}</section>`))

// HTML is shared by web and desktop. JSON encoding of View carries the same
// authorised graph for a read-only explorer.
func (v View) HTML(w io.Writer) error { return panel.Execute(w, v) }
func (v View) Text(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintln(&b, v.Name, v.Version)
	for _, section := range v.Navigation {
		fmt.Fprintln(&b, section.Label, section.Count)
	}
	for _, n := range v.Nodes {
		fmt.Fprintln(&b, n.Kind, n.ID)
	}
	for _, t := range v.Workflows {
		fmt.Fprintln(&b, "Propose", t.Entity, t.Name)
	}
	for _, e := range v.Edges {
		fmt.Fprintln(&b, e.From, "->", e.To)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
