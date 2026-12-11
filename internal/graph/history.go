package graph

import (
	"maps"
	"time"
)

type changeKind uint8

const (
	nodeAdded changeKind = iota
	linkAdded
	rideAdded
	attrSet
	locationAdded
	nodePlaced
	nodeRemoved
	linkRemoved
	rideRemoved
	attrRemoved
	typeChanged
)

// change is one accepted modification of the graph. Only the fields of its
// kind are set: node or link with their initial attrs, upper and lower, id,
// key and value, location, id and place, or id and typeName. Rides-over,
// placement and type changes also set source, the others carry theirs in
// node, link, location or value. A removal sets what names its subject,
// id for a node or link, upper and lower, or id and key, and source.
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
	typeName     string
	source       string
	attrs        map[attrKey]Value
}

// commit applies c, which the caller has validated, appends it to the
// history and hands it to the OnCommit function.
func (g *Graph) commit(c change) {
	g.apply(c)
	if g.onCommit != nil {
		g.onCommit(toRecord(c))
	}
}

func (g *Graph) apply(c change) {
	switch c.kind {
	case nodeAdded:
		g.nodes[c.node.ID] = c.node
		g.setInitial(c.node.ID, c.attrs)
	case linkAdded:
		g.links[c.link.ID] = c.link
		g.setInitial(c.link.ID, c.attrs)
	case rideAdded:
		addEdge(g.over, c.upper, c.lower)
		addEdge(g.under, c.lower, c.upper)
		g.rideSource[[2]ID{c.upper, c.lower}] = c.source
	case attrSet:
		if g.attrs[c.id] == nil {
			g.attrs[c.id] = map[attrKey]Value{}
		}
		g.attrs[c.id][c.key] = c.value
	case locationAdded:
		g.locations[c.location.ID] = c.location
	case nodePlaced:
		g.place(c.id, c.place, c.source)
	case nodeRemoved:
		delete(g.nodes, c.id)
		g.dropElement(c.id)
	case linkRemoved:
		delete(g.links, c.id)
		g.dropElement(c.id)
	case rideRemoved:
		removeEdge(g.over, c.upper, c.lower)
		removeEdge(g.under, c.lower, c.upper)
		delete(g.rideSource, [2]ID{c.upper, c.lower})
	case attrRemoved:
		delete(g.attrs[c.id], c.key)
	case typeChanged:
		if n, ok := g.nodes[c.id]; ok {
			n.Type = c.typeName
			g.nodes[c.id] = n
		} else if l, ok := g.links[c.id]; ok {
			l.Type = c.typeName
			g.links[c.id] = l
		}
	}
	g.history = append(g.history, c)
}

func (g *Graph) setInitial(id ID, attrs map[attrKey]Value) {
	if len(attrs) > 0 {
		g.attrs[id] = maps.Clone(attrs)
	}
}

// changeTime returns the time to record a new change at: the clock's time,
// or the time of the latest change if the clock reports an earlier one, so
// a clock stepped backwards cannot hide the change from At.
func (g *Graph) changeTime() time.Time {
	now := g.now()
	if n := len(g.history); n > 0 && now.Before(g.history[n-1].at) {
		return g.history[n-1].at
	}
	return now
}

// At returns a new graph holding the state of g as of t: every change made
// at or before t, with elements, relations, locations, placements and
// attribute values carrying their original source, and values their time. The returned graph accepts the same types as g. Changes to it do
// not affect g and vice versa. For a t after the latest change, At returns
// a copy of the current state.
//
// The history is replayed in the order the changes were made and stops at
// the first change made after t, so the result is always a state the graph
// actually had. Change times never decrease (see changeTime), so this also
// includes every change made at or before t.
func (g *Graph) At(t time.Time) *Graph {
	past := New(g.types)
	past.now = g.now
	for _, c := range g.history {
		if c.at.After(t) {
			break
		}
		past.apply(c)
	}
	return past
}
