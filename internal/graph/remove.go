package graph

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var (
	// ErrInUse reports a node or link that cannot be removed because links
	// end at it or it takes part in a rides-over relation. Errors that
	// wrap it are an *InUseError naming those dependents.
	ErrInUse = errors.New("element in use")
	// ErrUnknownRidesOver reports a rides-over relation that is not in the
	// graph.
	ErrUnknownRidesOver = errors.New("unknown rides-over relation")
	// ErrUnknownValue reports an attribute value that the node or link does
	// not hold.
	ErrUnknownValue = errors.New("unknown value")
)

// InUseError is the error RemoveNode and RemoveLink return for an element
// that others depend on. It wraps ErrInUse.
type InUseError struct {
	// Kind is "node" or "link".
	Kind string
	ID   ID
	// Links lists the links that end at a node, sorted.
	Links []ID
	// RidesOver lists the rides-over relations the element takes part in,
	// as upper and lower element, sorted by upper and then lower.
	RidesOver [][2]ID
}

func (e *InUseError) Error() string {
	var parts []string
	if len(e.Links) > 0 {
		parts = append(parts, fmt.Sprintf("links %s end at it", quoteIDs(e.Links)))
	}
	var lower, upper []ID
	for _, r := range e.RidesOver {
		if r[0] == e.ID {
			lower = append(lower, r[1])
		} else {
			upper = append(upper, r[0])
		}
	}
	if len(lower) > 0 {
		parts = append(parts, fmt.Sprintf("it rides over %s", quoteIDs(lower)))
	}
	if len(upper) > 0 {
		parts = append(parts, fmt.Sprintf("%s ride over it", quoteIDs(upper)))
	}
	return fmt.Sprintf("remove %s %q: %v: %s", e.Kind, e.ID, ErrInUse, strings.Join(parts, "; "))
}

func (e *InUseError) Unwrap() error { return ErrInUse }

// RemoveNode removes the node id together with its values and its
// placement, as one change made by source: graphs from At for earlier
// times still show all of them. It removes nothing and returns
// ErrUnknownNode when id is not a node in the graph, or an *InUseError
// when a link ends at the node or the node rides over or carries another
// element; those must be removed first.
func (g *Graph) RemoveNode(id ID, source string) error {
	if _, ok := g.nodes[id]; !ok {
		return fmt.Errorf("remove node %q: %w", id, ErrUnknownNode)
	}
	var ends []ID
	for _, l := range g.links {
		if l.A == id || l.B == id {
			ends = append(ends, l.ID)
		}
	}
	slices.Sort(ends)
	if err := g.checkNotInUse("node", id, ends); err != nil {
		return err
	}
	g.commit(change{kind: nodeRemoved, at: g.changeTime(), id: id, source: sourceOr(source)})
	return nil
}

// RemoveLink removes the link id together with its values, as one change
// made by source: graphs from At for earlier times still show both. It
// removes nothing and returns ErrUnknownElement when id is not a link in
// the graph, or an *InUseError when the link rides over or carries
// another element; those relations must be removed first.
func (g *Graph) RemoveLink(id ID, source string) error {
	if _, ok := g.links[id]; !ok {
		return fmt.Errorf("remove link %q: %w", id, ErrUnknownElement)
	}
	if err := g.checkNotInUse("link", id, nil); err != nil {
		return err
	}
	g.commit(change{kind: linkRemoved, at: g.changeTime(), id: id, source: sourceOr(source)})
	return nil
}

func (g *Graph) checkNotInUse(kind string, id ID, links []ID) error {
	var rides [][2]ID
	for _, lower := range g.RidesOver(id) {
		rides = append(rides, [2]ID{id, lower})
	}
	for _, upper := range g.Carries(id) {
		rides = append(rides, [2]ID{upper, id})
	}
	if len(links) == 0 && len(rides) == 0 {
		return nil
	}
	slices.SortFunc(rides, func(a, b [2]ID) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	return &InUseError{Kind: kind, ID: id, Links: links, RidesOver: rides}
}

// RemoveRidesOver removes the relation that upper rides over lower, as a
// change made by source. It removes nothing and returns ErrUnknownRidesOver when the graph does not
// hold that relation.
func (g *Graph) RemoveRidesOver(upper, lower ID, source string) error {
	if _, ok := g.over[upper][lower]; !ok {
		return fmt.Errorf("remove %q over %q: %w", upper, lower, ErrUnknownRidesOver)
	}
	g.commit(change{kind: rideRemoved, at: g.changeTime(), upper: upper, lower: lower, source: sourceOr(source)})
	return nil
}

// RemoveAttr removes the intended or observed value of attribute name of
// the node or link id, as a change made by source. It removes nothing and returns ErrUnknownElement
// when id is not in the graph, ErrUnknownValue when id holds no such
// value, or ErrMissingRequired when the type of id marks the attribute as
// required and the value in the other state is missing or empty.
func (g *Graph) RemoveAttr(id ID, name string, state State, source string) error {
	if !g.has(id) {
		return fmt.Errorf("remove attribute %q: %w: %q", name, ErrUnknownElement, id)
	}
	key := attrKey{name, state}
	if _, ok := g.attrs[id][key]; !ok {
		return fmt.Errorf("remove attribute %q of %q: %w: no %s value", name, id, ErrUnknownValue, state)
	}
	if g.soleRequiredValue(id, name, state) {
		return fmt.Errorf("remove attribute %q of %q: %w: it is the attribute's last value", name, id, ErrMissingRequired)
	}
	g.commit(change{kind: attrRemoved, at: g.changeTime(), id: id, key: key, source: sourceOr(source)})
	return nil
}

func (g *Graph) dropElement(id ID) {
	delete(g.attrs, id)
	if loc, ok := g.placed[id]; ok {
		delete(g.inside[loc], id)
		delete(g.placed, id)
		delete(g.placeSource, id)
	}
}

func removeEdge(m map[ID]map[ID]struct{}, from, to ID) {
	delete(m[from], to)
	if len(m[from]) == 0 {
		delete(m, from)
	}
}

func quoteIDs(ids []ID) string {
	s := ""
	for i, id := range ids {
		if i > 0 {
			s += ", "
		}
		s += fmt.Sprintf("%q", id)
	}
	return s
}
