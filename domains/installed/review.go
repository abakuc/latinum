// Package installed intersects a verified catalogue session and read-only
// host facts. It has no approval, account, import or financial writer.
package installed

import (
	"context"
	"errors"

	"github.com/abakuc/latinum/domains/catalogue"
	"github.com/abakuc/latinum/migration"
)

// Current is an additional prerequisite only. Call with a freshly resolved
// host session, retained reference and independently supplied instruction.
// Serialise with host changes and recheck financial policy separately.
func Current(a catalogue.Archive, s catalogue.Session, v catalogue.VoteReference, instruction []byte) bool {
	if s.Selection != v.Selection || !a.Current(s.Head, s.Grant, v, instruction) {
		return false
	}
	_, err := a.View(s.Head, s.Grant, s.Selection, s.Objects, s.Edges)
	return err == nil
}

// Comparison binds both observation axes to the same reviewed mapping pins.
// A broken optional package cannot rewrite or hide the financial result.
type Comparison struct {
	Selection catalogue.Selection
	Report    migration.Report
}

// Compare evaluates an explicitly requested business interpretation against
// the exact visible typed graph, including the package's cardinality constraints.
// The host confirms the source-to-ledger mapping and freezes the selection separately.
func Compare(ctx context.Context, a catalogue.Archive, s catalogue.Session, scope catalogue.Scope, pins migration.Pins, in migration.Input, rows *migration.Projection, business *migration.Business) (Comparison, error) {
	if scope != s.Grant.Scope || scope != s.Selection.Scope || scope.Tenant != in.Snapshot.Tenant || !s.Grant.Read || !s.Grant.PackageAllows || in.Business == nil {
		return Comparison{}, errors.New("denied")
	}
	result := Comparison{s.Selection, migration.Compare(ctx, pins, in.Snapshot, in.Financial, in.Business, rows, business)}
	view, err := a.View(s.Head, s.Grant, s.Selection, s.Objects, s.Edges)
	if err != nil || !matches(view, in.Business) {
		result.Report.Business = "blocked"
		result.Report.Unmapped = nil
	}
	return result, ctx.Err()
}

func matches(v catalogue.View, b *migration.Business) bool {
	if len(v.Nodes) != len(b.Labels) || len(v.Edges) != len(b.Edges) {
		return false
	}
	for _, node := range v.Nodes {
		if b.Labels[node.ID] == "" {
			return false
		}
	}
	edges := make(map[catalogue.Edge]bool, len(v.Edges))
	for _, edge := range v.Edges {
		edges[edge] = true
	}
	for _, edge := range b.Edges {
		k := catalogue.Edge{From: edge.From, To: edge.To}
		if !edges[k] {
			return false
		}
		delete(edges, k)
	}
	return true
}
