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

// TypeLayer returns the layer of the node or link type typeName in r.
func (r *Registry) TypeLayer(typeName string) (graph.Layer, bool) {
	t, ok := r.anyType(typeName)
	return t.Layer, ok
}

// AttrCheck reports whether the node or link type typeName in r declares
// the attribute attr and, if so, returns the Check of its value type.
func (r *Registry) AttrCheck(typeName, attr string) (func(value string) error, bool) {
	t, ok := r.anyType(typeName)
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

// AttrEqual reports whether the node or link type typeName in r declares
// the attribute attr and, if so, returns the Equal of its value type.
func (r *Registry) AttrEqual(typeName, attr string) (func(a, b string) bool, bool) {
	t, ok := r.anyType(typeName)
	if !ok {
		return nil, false
	}
	for _, a := range t.Attributes {
		if a.Name == attr {
			return a.Type.Equal, true
		}
	}
	return nil, false
}

// Required returns the attributes that the node or link type typeName in r
// marks as required, in file order. It returns nothing for an undefined
// type.
func (r *Registry) Required(typeName string) []string {
	t, _ := r.anyType(typeName)
	var names []string
	for _, a := range t.Attributes {
		if a.Required {
			names = append(names, a.Name)
		}
	}
	return names
}

func (r *Registry) anyType(name string) (Type, bool) {
	if t, ok := r.nodes[name]; ok {
		return t, true
	}
	t, ok := r.links[name]
	return t, ok
}
