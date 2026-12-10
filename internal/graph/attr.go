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
// ErrInvalidState for a state other than Intended or Observed, or
// ErrNoSource when source is empty.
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
	if g.attrs[id] == nil {
		g.attrs[id] = map[attrKey]Value{}
	}
	g.attrs[id][attrKey{name, state}] = Value{Value: value, Source: source, At: g.now()}
	return nil
}

// Attr returns the intended or observed value of attribute name of the
// node or link id.
func (g *Graph) Attr(id ID, state State, name string) (Value, bool) {
	v, ok := g.attrs[id][attrKey{name, state}]
	return v, ok
}
