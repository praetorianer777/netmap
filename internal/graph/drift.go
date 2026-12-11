package graph

import (
	"cmp"
	"slices"
)

// Drift is an attribute whose intended value differs from its observed
// value.
type Drift struct {
	ID       ID
	Name     string
	Intended Value
	Observed Value
}

// Drift returns every attribute of every node and link that has both an
// intended and an observed value that do not denote the same value of the
// attribute's value type (see Types.AttrEqual), ordered by element ID and
// then attribute name. Values of an attribute the type does not declare
// compare as exact strings.
func (g *Graph) Drift() []Drift {
	var out []Drift
	for id, attrs := range g.attrs {
		for k, want := range attrs {
			if k.state != Intended {
				continue
			}
			got, ok := attrs[attrKey{k.name, Observed}]
			if ok && !g.sameValue(id, k.name, want.Value, got.Value) {
				out = append(out, Drift{ID: id, Name: k.name, Intended: want, Observed: got})
			}
		}
	}
	slices.SortFunc(out, func(a, b Drift) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Name, b.Name))
	})
	return out
}
