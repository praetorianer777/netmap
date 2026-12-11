package graph

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
)

// ProblemKind names one way in which an element does not fit its type.
type ProblemKind string

const (
	// ProblemUndefinedType: the element's type is not defined, or not for
	// its kind, so its attributes cannot be checked either.
	ProblemUndefinedType ProblemKind = "undefined-type"
	// ProblemMissingRequired: the element holds no value that is not empty
	// for an attribute its type marks as required.
	ProblemMissingRequired ProblemKind = "missing-required"
	// ProblemUndeclaredAttribute: the element holds a value for an attribute
	// its type does not declare.
	ProblemUndeclaredAttribute ProblemKind = "undeclared-attribute"
	// ProblemLayerMismatch: the element is on another layer than its type.
	ProblemLayerMismatch ProblemKind = "layer-mismatch"
)

// Problem is one way in which an element does not fit its type.
type Problem struct {
	Kind ProblemKind
	// Attribute names the attribute for missing-required and
	// undeclared-attribute.
	Attribute string
	// TypeLayer is the layer the type defines, for layer-mismatch.
	TypeLayer Layer
}

// Misfit is a node or link that does not fit its type as the types are
// defined now, which happens when the types change after the element was
// added.
type Misfit struct {
	Subject Subject
	ID      ID
	Type    string
	Layer   Layer
	// Problems lists what is wrong, at least one: undefined-type alone, or
	// layer-mismatch, then missing-required and then undeclared-attribute
	// problems, each ordered by attribute name.
	Problems []Problem
}

// Misfits returns every node and then every link, each ordered by ID, that
// does not fit its type: whose type is not defined for its kind, that
// lacks a value that is not empty for a required attribute, that holds a
// value for an attribute its type does not declare, or that is on another
// layer than its type. Such elements stay in the graph; they can be
// removed, and SetType gives them another type.
func (g *Graph) Misfits() []Misfit {
	var out []Misfit
	for _, n := range g.Nodes() {
		if p := g.problems(n.ID, n.Type, n.Layer, g.types.HasNodeType(n.Type)); len(p) > 0 {
			out = append(out, Misfit{SubjectNode, n.ID, n.Type, n.Layer, p})
		}
	}
	for _, l := range g.Links() {
		if p := g.problems(l.ID, l.Type, l.Layer, g.types.HasLinkType(l.Type)); len(p) > 0 {
			out = append(out, Misfit{SubjectLink, l.ID, l.Type, l.Layer, p})
		}
	}
	return out
}

func (g *Graph) problems(id ID, typeName string, layer Layer, defined bool) []Problem {
	if !defined {
		return []Problem{{Kind: ProblemUndefinedType}}
	}
	var out []Problem
	if want, ok := g.types.TypeLayer(typeName); ok && want != layer {
		out = append(out, Problem{Kind: ProblemLayerMismatch, TypeLayer: want})
	}
	has := map[string]bool{}
	held := map[string]bool{}
	for k, v := range g.attrs[id] {
		held[k.name] = true
		if v.Value != "" {
			has[k.name] = true
		}
	}
	for _, name := range slices.Sorted(slices.Values(g.types.Required(typeName))) {
		if !has[name] {
			out = append(out, Problem{Kind: ProblemMissingRequired, Attribute: name})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(held)) {
		if _, ok := g.types.AttrCheck(typeName, name); !ok {
			out = append(out, Problem{Kind: ProblemUndeclaredAttribute, Attribute: name})
		}
	}
	return out
}

// SetType gives the node or link id the type typeName, so that an element
// whose type was removed or changed can fit again, and records source as
// who changed it; an empty source is stored as UnknownSource. The element keeps its
// ID, layer, values, links, relations and placement. It changes nothing
// and returns ErrUnknownElement when id is not in the graph,
// ErrUndefinedType when typeName is not a type of the element's kind,
// ErrLayerMismatch when the element's layer is not the layer typeName
// defines, ErrUndeclaredAttribute or ErrInvalidValue when a value the
// element holds does not fit typeName, or ErrMissingRequired when the
// element holds no value that is not empty for an attribute typeName
// requires; values can be removed or set before. Giving an element the
// type it has records nothing.
func (g *Graph) SetType(id ID, typeName, source string) error {
	var kind string
	var layer Layer
	var defined bool
	if n, ok := g.nodes[id]; ok {
		kind, layer, defined = "node", n.Layer, g.types.HasNodeType(typeName)
	} else if l, ok := g.links[id]; ok {
		kind, layer, defined = "link", l.Layer, g.types.HasLinkType(typeName)
	} else {
		return fmt.Errorf("set type: %w: %q", ErrUnknownElement, id)
	}
	if !defined {
		return fmt.Errorf("%s %q: %w: no %s type %q", kind, id, ErrUndefinedType, kind, typeName)
	}
	if err := g.checkTypeLayer(kind, id, typeName, layer); err != nil {
		return err
	}
	attrs := make([]AttrValue, 0, len(g.attrs[id]))
	for k, v := range g.attrs[id] {
		attrs = append(attrs, AttrValue{Name: k.name, State: k.state, Value: v.Value, Source: v.Source})
	}
	slices.SortFunc(attrs, func(a, b AttrValue) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), stateRank(a.State)-stateRank(b.State))
	})
	if _, err := g.initialAttrs(id, typeName, attrs, g.now()); err != nil {
		return err
	}
	if g.typeOf(id) == typeName {
		return nil
	}
	g.commit(change{kind: typeChanged, at: g.changeTime(), id: id, typeName: typeName, source: sourceOr(source)})
	return nil
}
