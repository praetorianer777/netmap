package graph

import (
	"errors"
	"fmt"
	"slices"
)

var (
	// ErrInUse reports a node or link that cannot be removed because links
	// end at it or it takes part in a rides-over relation.
	ErrInUse = errors.New("element in use")
	// ErrUnknownRidesOver reports a rides-over relation that is not in the
	// graph.
	ErrUnknownRidesOver = errors.New("unknown rides-over relation")
	// ErrUnknownValue reports an attribute value that the node or link does
	// not hold.
	ErrUnknownValue = errors.New("unknown value")
)

// RemoveNode removes the node id together with its values and its
// placement, as one change: graphs from At for earlier times still show
// all of them. It removes nothing and returns ErrUnknownNode when id is
// not a node in the graph, or ErrInUse when a link ends at the node or the
// node rides over or carries another element; those must be removed
// first.
func (g *Graph) RemoveNode(id ID) error {
	if _, ok := g.nodes[id]; !ok {
		return fmt.Errorf("remove node %q: %w", id, ErrUnknownNode)
	}
	var ends []ID
	for _, l := range g.links {
		if l.A == id || l.B == id {
			ends = append(ends, l.ID)
		}
	}
	if len(ends) > 0 {
		slices.Sort(ends)
		return fmt.Errorf("remove node %q: %w: links %s end at it", id, ErrInUse, quoteIDs(ends))
	}
	if err := g.checkNoRides("node", id); err != nil {
		return err
	}
	g.commit(change{kind: nodeRemoved, at: g.changeTime(), id: id})
	return nil
}

// RemoveLink removes the link id together with its values, as one change:
// graphs from At for earlier times still show both. It removes nothing and
// returns ErrUnknownElement when id is not a link in the graph, or
// ErrInUse when the link rides over or carries another element; those
// relations must be removed first.
func (g *Graph) RemoveLink(id ID) error {
	if _, ok := g.links[id]; !ok {
		return fmt.Errorf("remove link %q: %w", id, ErrUnknownElement)
	}
	if err := g.checkNoRides("link", id); err != nil {
		return err
	}
	g.commit(change{kind: linkRemoved, at: g.changeTime(), id: id})
	return nil
}

func (g *Graph) checkNoRides(kind string, id ID) error {
	if lower := g.RidesOver(id); len(lower) > 0 {
		return fmt.Errorf("remove %s %q: %w: it rides over %s", kind, id, ErrInUse, quoteIDs(lower))
	}
	if upper := g.Carries(id); len(upper) > 0 {
		return fmt.Errorf("remove %s %q: %w: %s ride over it", kind, id, ErrInUse, quoteIDs(upper))
	}
	return nil
}

// RemoveRidesOver removes the relation that upper rides over lower. It
// removes nothing and returns ErrUnknownRidesOver when the graph does not
// hold that relation.
func (g *Graph) RemoveRidesOver(upper, lower ID) error {
	if _, ok := g.over[upper][lower]; !ok {
		return fmt.Errorf("remove %q over %q: %w", upper, lower, ErrUnknownRidesOver)
	}
	g.commit(change{kind: rideRemoved, at: g.changeTime(), upper: upper, lower: lower})
	return nil
}

// RemoveAttr removes the intended or observed value of attribute name of
// the node or link id. It removes nothing and returns ErrUnknownElement
// when id is not in the graph, ErrUnknownValue when id holds no such
// value, or ErrMissingRequired when the type of id marks the attribute as
// required and this is its last value.
func (g *Graph) RemoveAttr(id ID, name string, state State) error {
	if !g.has(id) {
		return fmt.Errorf("remove attribute %q: %w: %q", name, ErrUnknownElement, id)
	}
	key := attrKey{name, state}
	if _, ok := g.attrs[id][key]; !ok {
		return fmt.Errorf("remove attribute %q of %q: %w: no %s value", name, id, ErrUnknownValue, state)
	}
	other := attrKey{name, Intended}
	if state == Intended {
		other.state = Observed
	}
	if _, ok := g.attrs[id][other]; !ok && slices.Contains(g.types.Required(g.typeOf(id)), name) {
		return fmt.Errorf("remove attribute %q of %q: %w: it is the attribute's last value", name, id, ErrMissingRequired)
	}
	g.commit(change{kind: attrRemoved, at: g.changeTime(), id: id, key: key})
	return nil
}

func (g *Graph) dropElement(id ID) {
	delete(g.attrs, id)
	if loc, ok := g.placed[id]; ok {
		delete(g.inside[loc], id)
		delete(g.placed, id)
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
