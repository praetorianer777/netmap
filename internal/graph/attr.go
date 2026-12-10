package graph

import (
	"errors"
	"fmt"
	"time"
)

// ErrNoSource reports an attribute value without the importer, collector
// or person that supplied it.
var ErrNoSource = errors.New("value without source")

// Value is an attribute value together with where it came from.
type Value struct {
	Value string
	// Source names the importer, collector or person that supplied Value,
	// such as "importer:netplan" or "user:alice".
	Source string
	// At is when the graph stored Value.
	At time.Time
}

// SetAttr stores value as attribute name of the node or link id, recording
// source and the current time. It stores nothing and returns
// ErrUnknownElement when id is not in the graph, or ErrNoSource when source
// is empty.
func (g *Graph) SetAttr(id ID, name, value, source string) error {
	if !g.has(id) {
		return fmt.Errorf("attribute %q: %w: %q", name, ErrUnknownElement, id)
	}
	if source == "" {
		return fmt.Errorf("attribute %q of %q: %w", name, id, ErrNoSource)
	}
	if g.attrs[id] == nil {
		g.attrs[id] = map[string]Value{}
	}
	g.attrs[id][name] = Value{Value: value, Source: source, At: g.now()}
	return nil
}

// Attr returns attribute name of the node or link id.
func (g *Graph) Attr(id ID, name string) (Value, bool) {
	v, ok := g.attrs[id][name]
	return v, ok
}
