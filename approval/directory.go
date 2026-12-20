package approval

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/abakuc/latinum/internal/book"
	"go.yaml.in/yaml/v3"
)

type Member struct {
	ID   string `json:"id" yaml:"id"`
	Name string `json:"name" yaml:"name"`
	Role string `json:"role" yaml:"role"`
}
type Workspace struct {
	Registrar bool       `json:"registrar,omitempty" yaml:"registrar,omitempty"`
	Accounts  book.Chart `json:"accounts,omitempty" yaml:"accounts,omitempty"`
	Scope     string     `json:"scope" yaml:"scope"`
	Name      string     `json:"name" yaml:"name"`
	Members   []Member   `json:"members" yaml:"members"`
}
type Directory struct {
	Workspaces []Workspace `json:"workspaces" yaml:"workspaces"`
}

// Frozen comparison identity assignments, including stores predating config.yml.
//
//go:embed testdata/original.yml
var original []byte

func Original() (Directory, error) { return ParseDirectory(original) }

func ParseDirectory(data []byte) (Directory, error) {
	var d Directory
	if len(data) > 65536 {
		return d, fmt.Errorf("directory exceeds 64 KiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&d); err != nil {
		return Directory{}, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return Directory{}, fmt.Errorf("expected one YAML document")
	}
	// Keep existing policy, wire and stored role identifiers stable.
	for _, w := range d.Workspaces {
		for i, m := range w.Members {
			if m.Role == "operations" {
				w.Members[i].Role = "maker"
			}
		}
	}
	return d, d.validate()
}
func label(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && len(s) <= 64 && strings.IndexFunc(s, unicode.IsControl) < 0
}
func (d Directory) validate() error {
	seen := map[string]bool{}
	for _, w := range d.Workspaces {
		if !validScope(w.Scope) || seen[w.Scope] || !label(w.Name) {
			return fmt.Errorf("invalid or duplicate workspace %q", w.Scope)
		}
		seen[w.Scope] = true
		if w.Registrar {
			tenant, code, _ := strings.Cut(w.Scope, "/")
			if len(code) != 4 || seen[tenant] {
				return fmt.Errorf("expected one scale-seven registrar per tenant")
			}
			seen[tenant] = true
		}
		if _, err := book.Accounts(w.Scope, w.Accounts); err != nil {
			return err
		}
		ids := map[string]bool{}
		counts := map[string]int{}
		for _, m := range w.Members {
			if !identifier.MatchString(m.ID) || ids[m.ID] || !label(m.Name) || !slices.Contains([]string{"admin", "maker", "reviewer"}, m.Role) {
				return fmt.Errorf("%s: invalid or duplicate member %q", w.Scope, m.ID)
			}
			ids[m.ID] = true
			counts[m.Role]++
		}
		if counts["admin"] < 2 || counts["maker"] < 1 || counts["reviewer"] < 2 || len(w.Members) > 64 {
			return fmt.Errorf("%s needs two admins, one payment operator and two reviewers, maximum 64 people", w.Scope)
		}
	}
	if len(seen) == 0 {
		return fmt.Errorf("at least one workspace is required")
	}
	return nil
}
func (d Directory) members(scope string) []Member {
	for _, w := range d.Workspaces {
		if w.Scope == scope {
			return w.Members
		}
	}
	return nil
}
func (d Directory) role(scope, p string) string {
	for _, m := range d.members(scope) {
		if m.ID == p {
			return m.Role
		}
	}
	return ""
}
func (d Directory) operators(scope string) []string {
	var people []string
	for _, m := range d.members(scope) {
		if m.Role != "admin" {
			people = append(people, m.ID)
		}
	}
	return people
}
func (d Directory) Chart(scope string) book.Chart {
	for _, w := range d.Workspaces {
		if w.Scope == scope {
			return w.Accounts
		}
	}
	return nil
}
