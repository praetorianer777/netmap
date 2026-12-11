package graph

import (
	"cmp"
	"slices"
)

// Drift is an attribute whose intended value differs from its observed
// value, or whose observed value is malformed (see Graph.Malformed).
// Intended is the zero Value, with an empty Source, when a malformed
// observed value has no intended value beside it.
type Drift struct {
	ID       ID
	Name     string
	Intended Value
	Observed Value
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
// attribute's value type (see Types.AttrEqual), and every attribute whose
// observed value is malformed, with or without an intended value, ordered
// by element ID and then attribute name. Values of an attribute the type
// does not declare compare as exact strings.
func (g *Graph) Drift() []Drift { return g.DriftOf(DriftQuery{}) }

// DriftOf returns the drift Drift returns that q keeps, in the same order.
// Elements, layers and attributes that q names but the graph does not
// hold match nothing.
func (g *Graph) DriftOf(q DriftQuery) []Drift {
	var out []Drift
	for id, attrs := range g.attrs {
		layer := g.layerOf(id)
		for k, got := range attrs {
			if k.state != Observed || !q.keeps(id, layer, k.name) {
				continue
			}
			want, ok := attrs[attrKey{k.name, Intended}]
			if g.malformed(id, k.name, got.Value) != "" || ok && !g.sameValue(id, k.name, want.Value, got.Value) {
				out = append(out, Drift{ID: id, Name: k.name, Intended: want, Observed: got})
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
