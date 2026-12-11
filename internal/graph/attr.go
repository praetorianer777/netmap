package graph

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"
)

var (
	// ErrNoSource reports an attribute value without the importer, collector
	// or person that supplied it.
	ErrNoSource = errors.New("value without source")
	// ErrInvalidState reports a state other than Intended or Observed.
	ErrInvalidState = errors.New("invalid state")
)

// State says whether a value is planned or found in the network. Intended
// and observed values of one attribute are stored apart and never replace
// each other.
type State string

const (
	Intended State = "intended"
	Observed State = "observed"
)

// Value is an attribute value together with where it came from.
type Value struct {
	Value string
	// Source names the importer, collector or person that supplied Value,
	// such as "importer:netplan" or "user:alice".
	Source string
	// At is when the graph stored Value.
	At time.Time
}

type attrKey struct {
	name  string
	state State
}

// SetAttr stores value as the intended or observed value of attribute name
// of the node or link id, recording source and the current time. It stores
// nothing and returns ErrUnknownElement when id is not in the graph,
// ErrInvalidState for a state other than Intended or Observed,
// ErrNoSource when source is empty, ErrUndeclaredAttribute when the type
// of id does not declare name, or an error wrapping ErrInvalidValue and the
// checker's error when value does not match the declared value type.
// Intended and observed values are checked alike.
func (g *Graph) SetAttr(id ID, state State, name, value, source string) error {
	if !g.has(id) {
		return fmt.Errorf("attribute %q: %w: %q", name, ErrUnknownElement, id)
	}
	if err := g.checkAttr(id, g.typeOf(id), AttrValue{name, state, value, source}); err != nil {
		return err
	}
	v := Value{Value: value, Source: source, At: g.changeTime()}
	g.commit(change{kind: attrSet, at: v.At, id: id, key: attrKey{name, state}, value: v})
	return nil
}

// AttrValue is an attribute value given when a node or link is added.
type AttrValue struct {
	Name  string
	State State
	Value string
	// Source names the importer, collector or person that supplied Value,
	// as for SetAttr.
	Source string
}

func (g *Graph) checkAttr(id ID, typeName string, a AttrValue) error {
	if a.State != Intended && a.State != Observed {
		return fmt.Errorf("attribute %q of %q: %w: %q", a.Name, id, ErrInvalidState, a.State)
	}
	if a.Source == "" {
		return fmt.Errorf("attribute %q of %q: %w", a.Name, id, ErrNoSource)
	}
	check, ok := g.types.AttrCheck(typeName, a.Name)
	if !ok {
		return fmt.Errorf("attribute %q of %q: %w: type %q does not declare it", a.Name, id, ErrUndeclaredAttribute, typeName)
	}
	if err := check(a.Value); err != nil {
		return fmt.Errorf("attribute %q of %q: %w: %w", a.Name, id, ErrInvalidValue, err)
	}
	return nil
}

// initialAttrs checks the values given when id is added and that they
// cover every attribute typeName requires, and returns them stamped with at.
func (g *Graph) initialAttrs(id ID, typeName string, attrs []AttrValue, at time.Time) (map[attrKey]Value, error) {
	out := make(map[attrKey]Value, len(attrs))
	has := map[string]bool{}
	for _, a := range attrs {
		if err := g.checkAttr(id, typeName, a); err != nil {
			return nil, err
		}
		k := attrKey{a.Name, a.State}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("attribute %q of %q: %w: %s", a.Name, id, ErrDuplicateValue, a.State)
		}
		out[k] = Value{Value: a.Value, Source: a.Source, At: at}
		has[a.Name] = true
	}
	for _, name := range g.types.Required(typeName) {
		if !has[name] {
			return nil, fmt.Errorf("%q: %w: %q of type %q", id, ErrMissingRequired, name, typeName)
		}
	}
	return out, nil
}

func (g *Graph) typeOf(id ID) string {
	if n, ok := g.nodes[id]; ok {
		return n.Type
	}
	return g.links[id].Type
}

// Attr returns the intended or observed value of attribute name of the
// node or link id.
func (g *Graph) Attr(id ID, state State, name string) (Value, bool) {
	v, ok := g.attrs[id][attrKey{name, state}]
	return v, ok
}

// NamedValue is one value of a node or link together with the attribute
// and state it belongs to.
type NamedValue struct {
	Name  string
	State State
	Value
}

// Attrs returns every value the node or link id holds, ordered by
// attribute name and then state, intended first. It returns nothing for an
// identifier that is not in the graph.
func (g *Graph) Attrs(id ID) []NamedValue {
	out := make([]NamedValue, 0, len(g.attrs[id]))
	for k, v := range g.attrs[id] {
		out = append(out, NamedValue{Name: k.name, State: k.state, Value: v})
	}
	slices.SortFunc(out, func(a, b NamedValue) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), stateRank(a.State)-stateRank(b.State))
	})
	return out
}

func stateRank(s State) int {
	if s == Intended {
		return 0
	}
	return 1
}
