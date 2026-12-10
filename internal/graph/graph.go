// Package graph holds netmap's multi-layer network graph: nodes and links,
// each on exactly one layer.
package graph

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
)

// ID names a node or a link.
type ID string

// Node is a device, interface or other element of the network.
type Node struct {
	ID    ID
	Type  string
	Layer Layer
}

// Link connects the nodes A and B.
type Link struct {
	ID    ID
	Type  string
	Layer Layer
	A, B  ID
}

// Graph is an in-memory network graph. It is not safe for concurrent use.
type Graph struct {
	nodes map[ID]Node
	links map[ID]Link
	over  map[ID]map[ID]struct{}
	under map[ID]map[ID]struct{}
}

// New returns an empty graph.
func New() *Graph {
	return &Graph{
		nodes: map[ID]Node{},
		links: map[ID]Link{},
		over:  map[ID]map[ID]struct{}{},
		under: map[ID]map[ID]struct{}{},
	}
}

// AddNode stores n. It returns ErrInvalidLayer, and stores nothing, when
// n has no layer or an unknown one.
func (g *Graph) AddNode(n Node) error {
	if !n.Layer.Valid() {
		return fmt.Errorf("node %q: %w: %q", n.ID, ErrInvalidLayer, n.Layer)
	}
	g.nodes[n.ID] = n
	return nil
}

// AddLink stores l. It returns ErrInvalidLayer, and stores nothing, when
// l has no layer or an unknown one.
func (g *Graph) AddLink(l Link) error {
	if !l.Layer.Valid() {
		return fmt.Errorf("link %q: %w: %q", l.ID, ErrInvalidLayer, l.Layer)
	}
	g.links[l.ID] = l
	return nil
}

// Node returns the node with the given ID.
func (g *Graph) Node(id ID) (Node, bool) {
	n, ok := g.nodes[id]
	return n, ok
}

// Link returns the link with the given ID.
func (g *Graph) Link(id ID) (Link, bool) {
	l, ok := g.links[id]
	return l, ok
}

// Nodes returns all nodes ordered by ID.
func (g *Graph) Nodes() []Node {
	return slices.SortedFunc(maps.Values(g.nodes), func(a, b Node) int { return cmp.Compare(a.ID, b.ID) })
}

// Links returns all links ordered by ID.
func (g *Graph) Links() []Link {
	return slices.SortedFunc(maps.Values(g.links), func(a, b Link) int { return cmp.Compare(a.ID, b.ID) })
}
