package types

import "github.com/praetorianer777/netmap/internal/graph"

var _ graph.Types = (*Registry)(nil)

// HasNodeType reports whether name is a node type in r.
func (r *Registry) HasNodeType(name string) bool {
	_, ok := r.nodes[name]
	return ok
}

// HasLinkType reports whether name is a link type in r.
func (r *Registry) HasLinkType(name string) bool {
	_, ok := r.links[name]
	return ok
}
