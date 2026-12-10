package graph

import (
	"maps"
	"slices"
)

// Impact returns every node and link that rides over id, directly or
// through other elements, ordered by ID. For id and for every node reached
// on the way, the links that end at the node and everything riding over
// them are included too. id itself is not included.
func (g *Graph) Impact(id ID) []ID {
	linksAt := map[ID][]ID{}
	for _, l := range g.links {
		linksAt[l.A] = append(linksAt[l.A], l.ID)
		if l.B != l.A {
			linksAt[l.B] = append(linksAt[l.B], l.ID)
		}
	}

	hit := map[ID]struct{}{id: {}}
	stack := []ID{id}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, next := range slices.Concat(linksAt[cur], slices.Collect(maps.Keys(g.under[cur]))) {
			if _, ok := hit[next]; !ok {
				hit[next] = struct{}{}
				stack = append(stack, next)
			}
		}
	}
	delete(hit, id)
	return slices.Sorted(maps.Keys(hit))
}
