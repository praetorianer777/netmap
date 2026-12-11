// Package graph holds netmap's multi-layer network graph: nodes and links,
// each on exactly one layer.
package graph

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// ID names a node or a link. Nodes and links share one namespace.
type ID string

var (
	// ErrEmptyID reports a node, link or location without an identifier.
	ErrEmptyID = errors.New("empty identifier")
	// ErrDuplicateID reports an identifier already used by a node or link,
	// or by another location.
	ErrDuplicateID = errors.New("identifier already used")
	// ErrUnknownNode reports a link end that is not a node in the graph.
	ErrUnknownNode = errors.New("unknown node")
	// ErrUnknownElement reports an identifier that is neither a node nor a
	// link in the graph.
	ErrUnknownElement = errors.New("unknown element")
	// ErrUndefinedType reports a node whose type is not a defined node type,
	// or a link whose type is not a defined link type.
	ErrUndefinedType = errors.New("undefined type")
	// ErrLayerMismatch reports a node or link whose layer is not the layer
	// its type defines.
	ErrLayerMismatch = errors.New("layer differs from the type's layer")
	// ErrUndeclaredAttribute reports an attribute that the type of its node
	// or link does not declare.
	ErrUndeclaredAttribute = errors.New("undeclared attribute")
	// ErrInvalidValue reports an attribute value that does not match the
	// value type declared for the attribute.
	ErrInvalidValue = errors.New("invalid value")
	// ErrMissingRequired reports a node or link that would be left without
	// a value, or with only empty values, for an attribute its type marks
	// as required.
	ErrMissingRequired = errors.New("missing required attribute")
	// ErrDuplicateValue reports an attribute given twice in the same state
	// among the initial values of a node or link.
	ErrDuplicateValue = errors.New("attribute value given twice")
)

// Types tells the graph which node and link types are defined and which
// attributes they declare. *types.Registry implements it.
type Types interface {
	// HasNodeType reports whether name is a defined node type.
	HasNodeType(name string) bool
	// HasLinkType reports whether name is a defined link type.
	HasLinkType(name string) bool
	// TypeLayer returns the layer that the node or link type typeName
	// defines. ok is false when the type defines no layer, and then
	// elements of the type may be on any layer.
	TypeLayer(typeName string) (layer Layer, ok bool)
	// AttrCheck reports whether the node or link type typeName declares
	// the attribute attr. If it does, check returns nil for a value that
	// matches the declared value type and an error describing the mismatch
	// otherwise. Node and link types share one namespace, so typeName alone
	// names the type.
	AttrCheck(typeName, attr string) (check func(value string) error, ok bool)
	// AttrEqual reports whether the node or link type typeName declares
	// the attribute attr. If it does, equal reports whether two values
	// denote the same value of the declared value type, even when they are
	// written differently.
	AttrEqual(typeName, attr string) (equal func(a, b string) bool, ok bool)
	// Required returns the attributes that the node or link type typeName
	// marks as required. It returns nothing for an undefined type.
	Required(typeName string) []string
}

// UnknownSource is the source the graph records for an element, relation,
// location or placement added without one, such as those in a history
// written before netmap recorded their sources.
const UnknownSource = "unknown"

// Node is a device, interface or other element of the network.
type Node struct {
	ID    ID
	Type  string
	Layer Layer
	// Source names the importer, collector or person that added the node,
	// as for Value.Source. AddNode stores UnknownSource when it is empty.
	Source string
}

// Link connects the nodes A and B.
type Link struct {
	ID    ID
	Type  string
	Layer Layer
	A, B  ID
	// Source names who added the link, as for Node.
	Source string
}

// Graph is an in-memory network graph. It is not safe for concurrent use.
type Graph struct {
	nodes     map[ID]Node
	links     map[ID]Link
	over      map[ID]map[ID]struct{}
	under     map[ID]map[ID]struct{}
	attrs     map[ID]map[attrKey]Value
	locations map[ID]Location
	placed    map[ID]ID
	inside    map[ID]map[ID]struct{}
	// rideSource and placeSource hold the sources of rides-over relations
	// and placements, which have no struct of their own to carry them.
	rideSource  map[[2]ID]string
	placeSource map[ID]string
	types       Types
	now         func() time.Time
	// history lists every accepted change in the order it was made; At
	// replays it.
	history  []change
	onCommit func(Record)
}

// New returns an empty graph that accepts only nodes and links of the
// types defined in types. It panics if types is nil.
func New(types Types) *Graph {
	if types == nil {
		panic("graph.New: nil Types")
	}
	return &Graph{
		nodes:       map[ID]Node{},
		links:       map[ID]Link{},
		over:        map[ID]map[ID]struct{}{},
		under:       map[ID]map[ID]struct{}{},
		attrs:       map[ID]map[attrKey]Value{},
		locations:   map[ID]Location{},
		placed:      map[ID]ID{},
		inside:      map[ID]map[ID]struct{}{},
		rideSource:  map[[2]ID]string{},
		placeSource: map[ID]string{},
		types:       types,
		now:         time.Now,
	}
}

// AddNode stores n together with its initial attribute values attrs, as
// one change: a past graph never shows n without them. n.Source records
// who added n; an empty one is stored as UnknownSource. It stores nothing
// and returns ErrEmptyID or ErrDuplicateID when n's identifier is empty or
// taken, ErrInvalidLayer when n has no layer or an unknown one,
// ErrUndefinedType when n's type is not a defined node type,
// ErrLayerMismatch when n's layer is not the layer its type defines, an error of
// SetAttr when a value in attrs is not acceptable, ErrDuplicateValue when
// attrs names one attribute twice in the same state, or ErrMissingRequired
// when attrs holds neither an intended nor an observed value that is not
// empty for an attribute that n's type marks as required.
func (g *Graph) AddNode(n Node, attrs ...AttrValue) error {
	if err := g.checkNewID("node", n.ID); err != nil {
		return err
	}
	if !n.Layer.Valid() {
		return fmt.Errorf("node %q: %w: %q", n.ID, ErrInvalidLayer, n.Layer)
	}
	if !g.types.HasNodeType(n.Type) {
		return fmt.Errorf("node %q: %w: no node type %q", n.ID, ErrUndefinedType, n.Type)
	}
	if err := g.checkTypeLayer("node", n.ID, n.Type, n.Layer); err != nil {
		return err
	}
	at := g.changeTime()
	initial, err := g.initialAttrs(n.ID, n.Type, attrs, at)
	if err != nil {
		return err
	}
	n.Source = sourceOr(n.Source)
	g.commit(change{kind: nodeAdded, at: at, node: n, attrs: initial})
	return nil
}

// AddLink stores l together with its initial attribute values attrs, as
// one change: a past graph never shows l without them. l.Source records
// who added l as for AddNode. It stores nothing and returns ErrEmptyID or
// ErrDuplicateID when l's identifier is empty or taken, ErrInvalidLayer
// when l has no layer or an unknown one, ErrUndefinedType when l's type is
// not a defined link type, ErrLayerMismatch when l's layer is not the
// layer its type defines, ErrUnknownNode when A or B is not a node in the
// graph, or the errors AddNode returns for attrs.
func (g *Graph) AddLink(l Link, attrs ...AttrValue) error {
	if err := g.checkNewID("link", l.ID); err != nil {
		return err
	}
	if !l.Layer.Valid() {
		return fmt.Errorf("link %q: %w: %q", l.ID, ErrInvalidLayer, l.Layer)
	}
	if !g.types.HasLinkType(l.Type) {
		return fmt.Errorf("link %q: %w: no link type %q", l.ID, ErrUndefinedType, l.Type)
	}
	if err := g.checkTypeLayer("link", l.ID, l.Type, l.Layer); err != nil {
		return err
	}
	for _, end := range []ID{l.A, l.B} {
		if _, ok := g.nodes[end]; !ok {
			return fmt.Errorf("link %q: %w: %q", l.ID, ErrUnknownNode, end)
		}
	}
	at := g.changeTime()
	initial, err := g.initialAttrs(l.ID, l.Type, attrs, at)
	if err != nil {
		return err
	}
	l.Source = sourceOr(l.Source)
	g.commit(change{kind: linkAdded, at: at, link: l, attrs: initial})
	return nil
}

func sourceOr(source string) string {
	if source == "" {
		return UnknownSource
	}
	return source
}

func (g *Graph) checkTypeLayer(kind string, id ID, typeName string, layer Layer) error {
	if want, ok := g.types.TypeLayer(typeName); ok && want != layer {
		return fmt.Errorf("%s %q: %w: on %s, type %q is on %s", kind, id, ErrLayerMismatch, layer, typeName, want)
	}
	return nil
}

func (g *Graph) checkNewID(kind string, id ID) error {
	if id == "" {
		return fmt.Errorf("%s: %w", kind, ErrEmptyID)
	}
	if g.has(id) {
		return fmt.Errorf("%s %q: %w", kind, id, ErrDuplicateID)
	}
	return nil
}

func (g *Graph) has(id ID) bool {
	_, isNode := g.nodes[id]
	_, isLink := g.links[id]
	return isNode || isLink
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
