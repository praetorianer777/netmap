package graph

import "time"

type changeKind uint8

const (
	nodeAdded changeKind = iota
	linkAdded
	rideAdded
	attrSet
	locationAdded
	nodePlaced
)

// change is one accepted modification of the graph. Only the fields of its
// kind are set: node, link, upper and lower, id, key and value, location,
// or id and place.
type change struct {
	kind         changeKind
	at           time.Time
	node         Node
	link         Link
	upper, lower ID
	id           ID
	key          attrKey
	value        Value
	location     Location
	place        ID
}

// commit applies c, which the caller has validated, and appends it to the
// history.
func (g *Graph) commit(c change) {
	switch c.kind {
	case nodeAdded:
		g.nodes[c.node.ID] = c.node
	case linkAdded:
		g.links[c.link.ID] = c.link
	case rideAdded:
		addEdge(g.over, c.upper, c.lower)
		addEdge(g.under, c.lower, c.upper)
	case attrSet:
		if g.attrs[c.id] == nil {
			g.attrs[c.id] = map[attrKey]Value{}
		}
		g.attrs[c.id][c.key] = c.value
	case locationAdded:
		g.locations[c.location.ID] = c.location
	case nodePlaced:
		g.place(c.id, c.place)
	}
	g.history = append(g.history, c)
}

// At returns a new graph holding the state of g as of t: every change made
// at or before t, with attribute values carrying their original source and
// time. The returned graph accepts the same types as g. Changes to it do
// not affect g and vice versa. For a t after the latest change, At returns
// a copy of the current state.
//
// The history is replayed in the order the changes were made and stops at
// the first change made after t, so the result is always a state the graph
// actually had, even if the clock went backwards.
func (g *Graph) At(t time.Time) *Graph {
	past := New(g.types)
	past.now = g.now
	for _, c := range g.history {
		if c.at.After(t) {
			break
		}
		past.commit(c)
	}
	return past
}
