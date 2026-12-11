package graph

import (
	"cmp"
	"slices"
)

// DriftKind says how the intended and observed values of a drifting
// attribute disagree.
type DriftKind string

const (
	// DriftMismatch is an attribute with an intended and an observed value
	// that differ, or whose observed value is malformed beside an intended
	// value.
	DriftMismatch DriftKind = "mismatch"
	// DriftNeverObserved is an attribute with an intended value but no
	// observed value.
	DriftNeverObserved DriftKind = "never-observed"
	// DriftNeverIntended is an attribute with an observed value but no
	// intended value.
	DriftNeverIntended DriftKind = "never-intended"
)

// Drift is an attribute whose intended value differs from its observed
// value, that has a value in only one state, or whose observed value is
// malformed (see Graph.Malformed). Intended or Observed is the zero
// Value, with an empty Source, when the attribute has no value in that
// state.
type Drift struct {
	ID       ID
	Name     string
	Kind     DriftKind
	Intended Value
	Observed Value
	// NotYetObserved is set when the observed value is older than the
	// intended value, so the network has not been observed since the
	// intended change.
	NotYetObserved bool
}

// DriftQuery narrows a drift list. Each field that is not empty keeps only
// drift that matches one of its values; the fields combine with AND, so a
// query with Layers l2 and l3 and Attrs mtu lists MTU drift of elements on
// l2 or l3. The zero DriftQuery keeps all drift.
type DriftQuery struct {
	// Elements are the IDs of the nodes and links whose drift is listed.
	Elements []ID
	// Layers are the layers of the nodes and links whose drift is listed.
	Layers []Layer
	// Attrs are the names of the attributes whose drift is listed.
	Attrs []string
}

func (q DriftQuery) keeps(id ID, layer Layer, name string) bool {
	return (len(q.Elements) == 0 || slices.Contains(q.Elements, id)) &&
		(len(q.Layers) == 0 || slices.Contains(q.Layers, layer)) &&
		(len(q.Attrs) == 0 || slices.Contains(q.Attrs, name))
}

// Drift returns every attribute of every node and link that has both an
// intended and an observed value that do not denote the same value of the
// attribute's value type (see Types.AttrEqual), every attribute that has an
// intended value but no observed value or an observed value but no intended
// value, and every attribute whose observed value is malformed, ordered by
// element ID and then attribute name. Drift whose observed value is older
// than its intended value is marked NotYetObserved. Values of an attribute the type
// does not declare compare as exact strings.
func (g *Graph) Drift() []Drift { return g.DriftOf(DriftQuery{}) }

// DriftOf returns the drift Drift returns that q keeps, in the same order.
// Elements, layers and attributes that q names but the graph does not
// hold match nothing.
func (g *Graph) DriftOf(q DriftQuery) []Drift {
	var out []Drift
	for id, attrs := range g.attrs {
		layer := g.layerOf(id)
		for k, v := range attrs {
			if !q.keeps(id, layer, k.name) {
				continue
			}
			if k.state == Intended {
				if _, ok := attrs[attrKey{k.name, Observed}]; !ok {
					out = append(out, Drift{ID: id, Name: k.name, Kind: DriftNeverObserved, Intended: v})
				}
				continue
			}
			want, ok := attrs[attrKey{k.name, Intended}]
			switch {
			case !ok:
				out = append(out, Drift{ID: id, Name: k.name, Kind: DriftNeverIntended, Observed: v})
			case ok && (g.malformed(id, k.name, v.Value) != "" || !g.sameValue(id, k.name, want.Value, v.Value)):
				out = append(out, Drift{ID: id, Name: k.name, Kind: DriftMismatch, Intended: want, Observed: v, NotYetObserved: v.At.Before(want.At)})
			}
		}
	}
	slices.SortFunc(out, func(a, b Drift) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Name, b.Name))
	})
	return out
}

func (g *Graph) layerOf(id ID) Layer {
	if n, ok := g.nodes[id]; ok {
		return n.Layer
	}
	return g.links[id].Layer
}
