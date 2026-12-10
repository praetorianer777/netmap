package graph

import (
	"maps"
	"slices"
)

// Impact returns every node and link that rides over id, directly or
// through other elements, ordered by ID. When id is a node, the links that
// end at it and everything riding over them are included too. id itself is
// not included.
func (g *Graph) Impact(id ID) []ID {
	hit := map[ID]struct{}{}
	stack := []ID{id}
	if _, ok := g.nodes[id]; ok {
		for _, l := range g.links {
			if l.A == id || l.B == id {
				hit[l.ID] = struct{}{}
				stack = append(stack, l.ID)
			}
		}
	}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for up := range g.under[cur] {
			if _, ok := hit[up]; !ok {
				hit[up] = struct{}{}
				stack = append(stack, up)
			}
		}
	}
	delete(hit, id)
	return slices.Sorted(maps.Keys(hit))
}
