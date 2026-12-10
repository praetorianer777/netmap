package graph

import (
	"maps"
	"slices"
)

// AddRidesOver records that the node or link upper rides over the node or
// link lower, for example a VXLAN tunnel over an underlay link. Recording
// the same pair again changes nothing.
func (g *Graph) AddRidesOver(upper, lower ID) error {
	addEdge(g.over, upper, lower)
	addEdge(g.under, lower, upper)
	return nil
}

// RidesOver returns the elements id rides over directly, ordered by ID.
func (g *Graph) RidesOver(id ID) []ID { return sortedKeys(g.over[id]) }

// Carries returns the elements that ride over id directly, ordered by ID.
func (g *Graph) Carries(id ID) []ID { return sortedKeys(g.under[id]) }

func addEdge(m map[ID]map[ID]struct{}, from, to ID) {
	if m[from] == nil {
		m[from] = map[ID]struct{}{}
	}
	m[from][to] = struct{}{}
}

func sortedKeys(s map[ID]struct{}) []ID { return slices.Sorted(maps.Keys(s)) }
