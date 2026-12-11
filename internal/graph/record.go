package graph

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"
)

// RecordKind names the kind of change a Record holds.
type RecordKind string

const (
	RecordNodeAdded        RecordKind = "node-added"
	RecordLinkAdded        RecordKind = "link-added"
	RecordRidesOverAdded   RecordKind = "rides-over-added"
	RecordValueSet         RecordKind = "value-set"
	RecordLocationAdded    RecordKind = "location-added"
	RecordNodePlaced       RecordKind = "node-placed"
	RecordNodeRemoved      RecordKind = "node-removed"
	RecordLinkRemoved      RecordKind = "link-removed"
	RecordRidesOverRemoved RecordKind = "rides-over-removed"
	RecordValueRemoved     RecordKind = "value-removed"
	RecordTypeChanged      RecordKind = "type-changed"
)

var recordKinds = map[changeKind]RecordKind{
	nodeAdded:     RecordNodeAdded,
	linkAdded:     RecordLinkAdded,
	rideAdded:     RecordRidesOverAdded,
	attrSet:       RecordValueSet,
	locationAdded: RecordLocationAdded,
	nodePlaced:    RecordNodePlaced,
	nodeRemoved:   RecordNodeRemoved,
	linkRemoved:   RecordLinkRemoved,
	rideRemoved:   RecordRidesOverRemoved,
	attrRemoved:   RecordValueRemoved,
	typeChanged:   RecordTypeChanged,
}

// ErrInvalidRecord reports a record that Replay cannot apply: an unknown
// kind, a missing identifier, a subject that does not fit the graph, or a
// time before the graph's latest change.
var ErrInvalidRecord = errors.New("invalid record")

// Record is one committed change of a graph, complete enough to apply it
// again to an empty graph with Replay. OnCommit hands out every change as
// a Record so that it can be stored. Only the fields of its kind are set:
//
//   - node-added: Node, including its Source, and Attrs
//   - link-added: Link, including its Source, and Attrs
//   - rides-over-added: Upper, Lower and Source
//   - rides-over-removed: Upper, Lower and Source
//   - value-set: ID and Attr, including its Value and Source
//   - value-removed: ID, Attr's Name and State, and Source
//   - location-added: Location, including its Source
//   - node-placed: ID, Place and Source
//   - node-removed and link-removed: ID and Source
//   - type-changed: ID, Type, the element's new type, and Source
//
// Values carry no time of their own: every value a record holds was stored
// at the record's At.
//
// Records written before netmap recorded the source of nodes, links,
// rides-over relations, locations, placements and removals lack it. Replay stores
// UnknownSource for them.
type Record struct {
	Kind     RecordKind
	At       time.Time
	Node     Node
	Link     Link
	Upper    ID
	Lower    ID
	ID       ID
	Attr     AttrValue
	Attrs    []AttrValue
	Location Location
	Place    ID
	Type     string
	Source   string
}

// OnCommit makes g call f with every change it commits from now on, right
// after the change is applied and before the method that made it returns.
// Changes made by Replay and changes to graphs returned by At are not
// passed to f. A later call replaces f; nil removes it.
func (g *Graph) OnCommit(f func(Record)) { g.onCommit = f }

// SetClock makes g take the time of new changes from now instead of
// time.Now. Change times still never decrease (see At).
func (g *Graph) SetClock(now func() time.Time) { g.now = now }

// Replay applies r, a change that a graph committed earlier, with its
// original time, so that a graph rebuilt from a stored history has the
// same At for every time as the graph that recorded it. It does not call
// the OnCommit function.
//
// Replay trusts that r was valid when it was recorded: it does not check
// types, attribute declarations or values against the graph's Types, which
// may have changed since. It returns ErrInvalidRecord and applies nothing
// when r's kind is unknown, an identifier it needs is empty, it adds an
// element or location that exists or refers to one that does not, or its
// time is before the graph's latest change.
func (g *Graph) Replay(r Record) error {
	c, err := g.fromRecord(r)
	if err != nil {
		return fmt.Errorf("%w: %s at %s: %w", ErrInvalidRecord, r.Kind, r.At.Format(time.RFC3339Nano), err)
	}
	if n := len(g.history); n > 0 && c.at.Before(g.history[n-1].at) {
		return fmt.Errorf("%w: %s at %s is before the latest change at %s", ErrInvalidRecord,
			r.Kind, r.At.Format(time.RFC3339Nano), g.history[n-1].at.Format(time.RFC3339Nano))
	}
	g.apply(c)
	return nil
}

func (g *Graph) fromRecord(r Record) (change, error) {
	c := change{at: r.At}
	switch r.Kind {
	case RecordNodeAdded:
		if err := g.replayNew(r.Node.ID); err != nil {
			return c, err
		}
		c.kind, c.node, c.attrs = nodeAdded, r.Node, recordAttrs(r.Attrs, r.At)
		c.node.Source = sourceOr(c.node.Source)
	case RecordLinkAdded:
		if err := g.replayNew(r.Link.ID); err != nil {
			return c, err
		}
		for _, end := range []ID{r.Link.A, r.Link.B} {
			if _, ok := g.nodes[end]; !ok {
				return c, fmt.Errorf("link %q: %w: %q", r.Link.ID, ErrUnknownNode, end)
			}
		}
		c.kind, c.link, c.attrs = linkAdded, r.Link, recordAttrs(r.Attrs, r.At)
		c.link.Source = sourceOr(c.link.Source)
	case RecordRidesOverAdded, RecordRidesOverRemoved:
		for _, id := range []ID{r.Upper, r.Lower} {
			if !g.has(id) {
				return c, fmt.Errorf("%w: %q", ErrUnknownElement, id)
			}
		}
		c.kind, c.upper, c.lower, c.source = rideAdded, r.Upper, r.Lower, sourceOr(r.Source)
		if r.Kind == RecordRidesOverRemoved {
			if _, ok := g.over[r.Upper][r.Lower]; !ok {
				return c, fmt.Errorf("%q over %q: %w", r.Upper, r.Lower, ErrUnknownRidesOver)
			}
			c.kind = rideRemoved
		}
	case RecordValueSet, RecordValueRemoved:
		if !g.has(r.ID) {
			return c, fmt.Errorf("%w: %q", ErrUnknownElement, r.ID)
		}
		if r.Attr.Name == "" || (r.Attr.State != Intended && r.Attr.State != Observed) {
			return c, fmt.Errorf("attribute %q in state %q", r.Attr.Name, r.Attr.State)
		}
		c.kind, c.id, c.key = attrSet, r.ID, attrKey{r.Attr.Name, r.Attr.State}
		c.value = Value{Value: r.Attr.Value, Source: r.Attr.Source, At: r.At}
		if r.Kind == RecordValueRemoved {
			if _, ok := g.attrs[r.ID][c.key]; !ok {
				return c, fmt.Errorf("%q: %w: %s %q", r.ID, ErrUnknownValue, r.Attr.State, r.Attr.Name)
			}
			c.kind, c.value, c.source = attrRemoved, Value{}, sourceOr(r.Source)
		}
	case RecordLocationAdded:
		if r.Location.ID == "" {
			return c, ErrEmptyID
		}
		if _, ok := g.locations[r.Location.ID]; ok {
			return c, fmt.Errorf("location %q: %w", r.Location.ID, ErrDuplicateID)
		}
		c.kind, c.location = locationAdded, r.Location
		c.location.Source = sourceOr(c.location.Source)
	case RecordNodePlaced:
		if _, ok := g.nodes[r.ID]; !ok {
			return c, fmt.Errorf("%w: %q", ErrUnknownNode, r.ID)
		}
		if _, ok := g.locations[r.Place]; !ok {
			return c, fmt.Errorf("%w: %q", ErrUnknownLocation, r.Place)
		}
		c.kind, c.id, c.place, c.source = nodePlaced, r.ID, r.Place, sourceOr(r.Source)
	case RecordNodeRemoved:
		if _, ok := g.nodes[r.ID]; !ok {
			return c, fmt.Errorf("%w: %q", ErrUnknownNode, r.ID)
		}
		c.kind, c.id, c.source = nodeRemoved, r.ID, sourceOr(r.Source)
	case RecordLinkRemoved:
		if _, ok := g.links[r.ID]; !ok {
			return c, fmt.Errorf("%w: %q", ErrUnknownElement, r.ID)
		}
		c.kind, c.id, c.source = linkRemoved, r.ID, sourceOr(r.Source)
	case RecordTypeChanged:
		if !g.has(r.ID) {
			return c, fmt.Errorf("%w: %q", ErrUnknownElement, r.ID)
		}
		if r.Type == "" {
			return c, fmt.Errorf("%q: empty type", r.ID)
		}
		c.kind, c.id, c.typeName, c.source = typeChanged, r.ID, r.Type, sourceOr(r.Source)
	default:
		return c, fmt.Errorf("unknown kind %q", r.Kind)
	}
	return c, nil
}

func (g *Graph) replayNew(id ID) error {
	if id == "" {
		return ErrEmptyID
	}
	if g.has(id) {
		return fmt.Errorf("%q: %w", id, ErrDuplicateID)
	}
	return nil
}

func recordAttrs(attrs []AttrValue, at time.Time) map[attrKey]Value {
	if len(attrs) == 0 {
		return nil
	}
	out := make(map[attrKey]Value, len(attrs))
	for _, a := range attrs {
		out[attrKey{a.Name, a.State}] = Value{Value: a.Value, Source: a.Source, At: at}
	}
	return out
}

func toRecord(c change) Record {
	r := Record{Kind: recordKinds[c.kind], At: c.at}
	switch c.kind {
	case nodeAdded:
		r.Node, r.Attrs = c.node, initialList(c.attrs)
	case linkAdded:
		r.Link, r.Attrs = c.link, initialList(c.attrs)
	case rideAdded:
		r.Upper, r.Lower, r.Source = c.upper, c.lower, c.source
	case rideRemoved:
		r.Upper, r.Lower, r.Source = c.upper, c.lower, c.source
	case attrSet:
		r.ID = c.id
		r.Attr = AttrValue{Name: c.key.name, State: c.key.state, Value: c.value.Value, Source: c.value.Source}
	case attrRemoved:
		r.ID = c.id
		r.Attr = AttrValue{Name: c.key.name, State: c.key.state}
		r.Source = c.source
	case locationAdded:
		r.Location = c.location
	case nodePlaced:
		r.ID, r.Place, r.Source = c.id, c.place, c.source
	case nodeRemoved, linkRemoved:
		r.ID, r.Source = c.id, c.source
	case typeChanged:
		r.ID, r.Type, r.Source = c.id, c.typeName, c.source
	}
	return r
}

func initialList(attrs map[attrKey]Value) []AttrValue {
	if len(attrs) == 0 {
		return nil
	}
	out := make([]AttrValue, 0, len(attrs))
	for k, v := range attrs {
		out = append(out, AttrValue{Name: k.name, State: k.state, Value: v.Value, Source: v.Source})
	}
	slices.SortFunc(out, func(a, b AttrValue) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), stateRank(a.State)-stateRank(b.State))
	})
	return out
}
