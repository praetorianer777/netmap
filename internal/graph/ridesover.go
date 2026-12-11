package graph

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// ErrCycle reports a rides-over relation that would make an element ride
// over itself, directly or through other elements.
var ErrCycle = errors.New("rides-over cycle")

// AddRidesOver records that the node or link upper rides over the node or
// link lower, for example a VXLAN tunnel over an underlay link, and records
// source as who added the relation; an empty source is stored as
// UnknownSource. Recording the same pair again changes nothing, not even
// the source. It stores nothing and returns
// ErrUnknownElement when upper or lower is not a node or link in the graph,
// or ErrCycle when lower already rides over upper or the two are the same.
func (g *Graph) AddRidesOver(upper, lower ID, source string) error {
	for _, id := range []ID{upper, lower} {
		if !g.has(id) {
			return fmt.Errorf("%q over %q: %w: %q", upper, lower, ErrUnknownElement, id)
		}
	}
	if g.reaches(lower, upper) {
		return fmt.Errorf("%q over %q: %w", upper, lower, ErrCycle)
	}
	if _, ok := g.over[upper][lower]; ok {
		return nil
	}
	g.commit(change{kind: rideAdded, at: g.changeTime(), upper: upper, lower: lower, source: sourceOr(source)})
	return nil
}

// RidesOver returns the elements id rides over directly, ordered by ID.
func (g *Graph) RidesOver(id ID) []ID { return sortedKeys(g.over[id]) }

// RidesOverSource returns who recorded that upper rides over lower, and
// false when the graph does not hold that relation.
func (g *Graph) RidesOverSource(upper, lower ID) (string, bool) {
	src, ok := g.rideSource[[2]ID{upper, lower}]
	return src, ok
}

// Carries returns the elements that ride over id directly, ordered by ID.
func (g *Graph) Carries(id ID) []ID { return sortedKeys(g.under[id]) }

// reaches reports whether from is to or rides over to through any chain.
func (g *Graph) reaches(from, to ID) bool {
	seen := map[ID]bool{}
	stack := []ID{from}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id == to {
			return true
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		for next := range g.over[id] {
			stack = append(stack, next)
		}
	}
	return false
}

func addEdge(m map[ID]map[ID]struct{}, from, to ID) {
	if m[from] == nil {
		m[from] = map[ID]struct{}{}
	}
	m[from][to] = struct{}{}
}

func sortedKeys(s map[ID]struct{}) []ID { return slices.Sorted(maps.Keys(s)) }
