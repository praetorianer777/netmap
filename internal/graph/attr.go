package graph

import (
	"errors"
	"fmt"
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
	if state != Intended && state != Observed {
		return fmt.Errorf("attribute %q of %q: %w: %q", name, id, ErrInvalidState, state)
	}
	if source == "" {
		return fmt.Errorf("attribute %q of %q: %w", name, id, ErrNoSource)
	}
	typeName := g.typeOf(id)
	check, ok := g.types.AttrCheck(typeName, name)
	if !ok {
		return fmt.Errorf("attribute %q of %q: %w: type %q does not declare it", name, id, ErrUndeclaredAttribute, typeName)
	}
	if err := check(value); err != nil {
		return fmt.Errorf("attribute %q of %q: %w: %w", name, id, ErrInvalidValue, err)
	}
	v := Value{Value: value, Source: source, At: g.now()}
	g.commit(change{kind: attrSet, at: v.At, id: id, key: attrKey{name, state}, value: v})
	return nil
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
