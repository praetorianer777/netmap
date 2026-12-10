package graph

import (
	"maps"
	"slices"
)

// Impact returns every node and link that rides over id, directly or
// through other elements, ordered by ID. id itself is not included.
func (g *Graph) Impact(id ID) []ID {
	hit := map[ID]struct{}{}
	stack := []ID{id}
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
	return slices.Sorted(maps.Keys(hit))
}
