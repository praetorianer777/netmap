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

// AttrCheck reports whether the node or link type typeName in r declares
// the attribute attr and, if so, returns the Check of its value type.
func (r *Registry) AttrCheck(typeName, attr string) (func(value string) error, bool) {
	t, ok := r.nodes[typeName]
	if !ok {
		t, ok = r.links[typeName]
	}
	if !ok {
		return nil, false
	}
	for _, a := range t.Attributes {
		if a.Name == attr {
			return a.Type.Check, true
		}
	}
	return nil, false
}
