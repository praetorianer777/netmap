// Package merge merges an imported fragment into the graph. A fragment
// element that matches an element of the same type already in the graph on
// one of the type's identity keys merges into it; every other element
// becomes a new one. As an exception, two elements whose chassis-id values
// both exist and differ never merge, whatever key they share, so devices
// left with the same hostname stay apart (NETMAP-R129).
//
// Merging happens in two steps so that the changes can be shown before they
// are made: Compute works out a Plan without touching the graph, Plan.Preview
// describes it with old and new values for a person to check, and Apply
// carries it out.
package merge

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/types"
)

var (
	// ErrAmbiguous reports a fragment element whose identity matches more
	// than one element of the graph.
	ErrAmbiguous = errors.New("identity matches several elements")
	// ErrKeysDisagree reports a fragment element whose identity keys match
	// different elements of the graph, such as one switch by serial number
	// and another by hostname. It wraps ErrAmbiguous.
	ErrKeysDisagree = fmt.Errorf("identity keys point to different elements: %w", ErrAmbiguous)
	// ErrDuplicateIdentity reports two elements of one fragment that have
	// the same type and identity.
	ErrDuplicateIdentity = errors.New("identity given twice in fragment")
	// ErrNoIdentity reports a fragment element that lacks a value for at
	// least one attribute of every identity key of its type.
	ErrNoIdentity = errors.New("no value for identity attribute")
	// ErrEndsDiffer reports a fragment link that matches a link of the
	// graph whose ends are other nodes.
	ErrEndsDiffer = errors.New("link ends differ from matched link")
	// ErrStale reports a plan that no longer fits the graph, because the
	// graph changed after the plan was computed.
	ErrStale = errors.New("plan does not fit the graph")
)

// Plan lists the changes that merging a fragment makes to a graph. It
// holds graph IDs only, except for From, which names the fragment element
// a change comes from.
type Plan struct {
	Nodes     []NodeChange
	Links     []LinkChange
	RidesOver []RidesOver
	// IDs maps each fragment ID to the graph ID its element merges into or
	// is added as.
	IDs map[graph.ID]graph.ID
	// Source names where the fragment came from, such as
	// "importer:netplan". Compute leaves it empty; Pending sets it from the
	// source the import was staged with. Apply records it as the source of
	// the nodes, links and rides-over relations it adds, except for a node
	// or link whose own Source is set.
	Source string
	// RemoveNodes, RemoveLinks and RemoveRidesOver list what the graph
	// holds only because Source reported it and what the fragment no longer
	// contains; Apply removes them. Compute leaves them empty; see
	// ComputeFrom.
	RemoveNodes     []graph.ID
	RemoveLinks     []graph.ID
	RemoveRidesOver []RidesOver
}

// NodeChange is a node that merging adds or changes.
type NodeChange struct {
	// From is the node's ID in the fragment.
	From graph.ID
	// New is true when the node is added, and false when the fragment node
	// matched Node in the graph.
	New  bool
	Node graph.Node
	// Attrs are the initial values of a new node, or the values to set on
	// a matched one. Values the matched node already holds with the same
	// source are left out.
	Attrs []graph.AttrValue
	// MatchedBy names the attributes of the first identity key by which the
	// fragment node matched Node; it is nil for a new node.
	MatchedBy []string
	// Contradicts lists the values of Attrs for an attribute of an identity
	// key the node did not match by that replace a different value Node
	// holds in the same state, such as another serial number for a switch
	// matched by hostname and site. They hint that the fragment describes
	// a replaced device or that a record is wrong.
	Contradicts []graph.AttrValue
}

// LinkChange is a link that merging adds or changes. Its fields mean what
// they mean in NodeChange; Link.A and Link.B are graph IDs.
type LinkChange struct {
	From        graph.ID
	New         bool
	Link        graph.Link
	Attrs       []graph.AttrValue
	MatchedBy   []string
	Contradicts []graph.AttrValue
}

// RidesOver is a rides-over relation between graph elements that merging
// adds or removes.
type RidesOver struct {
	Upper, Lower graph.ID
}

// Empty reports whether applying p would change nothing.
func (p Plan) Empty() bool {
	return len(p.RidesOver) == 0 && len(p.RemoveNodes) == 0 && len(p.RemoveLinks) == 0 && len(p.RemoveRidesOver) == 0 &&
		!slices.ContainsFunc(p.Nodes, func(c NodeChange) bool { return c.New || len(c.Attrs) > 0 }) &&
		!slices.ContainsFunc(p.Links, func(c LinkChange) bool { return c.New || len(c.Attrs) > 0 })
}

// Compute works out how frag merges into g, whose types reg defines,
// without changing g.
//
// A type has one or more identity keys (see types.Type.Identity). A
// fragment node matches a graph node of the same type when, for every
// attribute of at least one of those keys, a value the fragment gives (in
// either state) equals a value the graph node holds (in either state). A
// key counts only when the fragment node gives a value that is not empty
// for each of its attributes; a partly given key matches nothing, and empty
// values match nothing. Values compare by their value type, as drift
// compares them (see types.ValueType.Equal), so "AA-BB-CC-00-11-22" and
// "aa:bb:cc:00:11:22" are the same MAC address; the duplicate check within
// the fragment compares the same way. Links match the same way among links, and a matched link must connect the nodes the fragment
// link's ends merge into. A link whose type declares its ends (see
// types.Type.Ends) also matches a graph link it equals with its ends in
// the opposite order: then the values of each pair of end attributes are
// swapped before they are compared and stored, and the matched link must
// connect the fragment link's end nodes the other way round. A link whose
// type declares no ends, such as one identified by a circuit ID, matches
// whichever way round it connects the matched link's nodes. Two links of
// one fragment that are the same link given from either end are
// duplicates.
//
// A fragment element that matches nothing becomes a new element whose ID
// is derived from its type and the values of the first identity key, in
// the type's order, that the fragment gives completely, such as
// "router:core1"; see NewID. The ID is fixed once the element exists, so
// later imports that also know an earlier key do not rename it. For an
// identity attribute the fragment gives in both states, the value listed
// first in the fragment is used.
//
// Compute checks everything Apply would check: types, attribute names,
// values, states and sources, required attributes (an empty value counts
// as missing), link ends and rides-over cycles. It returns an error, and no plan, when a
// check fails, when a fragment element matches more than one graph element
// (ErrAmbiguous, or ErrKeysDisagree when no single key matches them all),
// when two fragment elements of one type share the values of an identity
// key (ErrDuplicateIdentity), or when a fragment element gives no identity
// key completely (ErrNoIdentity).
//
// A matched element may give a value for an attribute of another identity
// key than the one it matched by that differs from the value the graph
// holds in the same state. Compute does not refuse it but lists it in
// Contradicts, so that the preview shows the contradiction before the
// value is replaced.
func Compute(g *graph.Graph, reg *types.Registry, frag importer.Fragment) (Plan, error) {
	c := &computer{
		g:       g,
		reg:     reg,
		p:       Plan{IDs: map[graph.ID]graph.ID{}},
		taken:   map[graph.ID]bool{},
		seen:    map[graph.ID]bool{},
		planned: map[string][]planned{},
	}
	for _, e := range frag.Nodes {
		if err := c.node(e); err != nil {
			return Plan{}, err
		}
	}
	for _, e := range frag.Links {
		if err := c.link(e); err != nil {
			return Plan{}, err
		}
	}
	for _, r := range frag.RidesOver {
		if err := c.ride(r); err != nil {
			return Plan{}, err
		}
	}
	return c.p, nil
}

type computer struct {
	g     *graph.Graph
	reg   *types.Registry
	p     Plan
	taken map[graph.ID]bool
	seen  map[graph.ID]bool
	// planned lists, per type, the identities of the fragment elements
	// handled so far, to find duplicates within the fragment.
	planned map[string][]planned
}

type planned struct {
	from    graph.ID
	id      identity
	chassis []string
}

// chassisAttr is the attribute whose values keep two elements apart when
// both carry one and they differ, even when an identity key matches
// (NETMAP-R129). It is not an identity key itself: a matching chassis ID
// alone merges nothing.
const chassisAttr = "chassis-id"

// chassisDiffer reports whether a and b, chassis IDs of elements of type
// t, are both given and share no value.
func (c *computer) chassisDiffer(t types.Type, a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	eq, ok := c.reg.AttrEqual(t.Name, chassisAttr)
	if !ok {
		return false
	}
	return !slices.ContainsFunc(a, func(v string) bool {
		return slices.ContainsFunc(b, func(w string) bool { return eq(v, w) })
	})
}

func (c *computer) graphChassis(id graph.ID) []string {
	var out []string
	for _, s := range []graph.State{graph.Intended, graph.Observed} {
		if v, ok := c.g.Attr(id, s, chassisAttr); ok && v.Value != "" {
			out = append(out, v.Value)
		}
	}
	return out
}

// identity holds, per attribute of any identity key, the values that are
// not empty an element carries in either state.
type identity map[string][]string

// sharesKey reports whether a and b, identities of elements of type t,
// share a value for every attribute of key, which needs both to carry the
// key completely. Values compare by the Equal of the attribute's value
// type, as drift compares them.
func (c *computer) sharesKey(t types.Type, a, b identity, key []string) bool {
	for _, k := range key {
		if !slices.ContainsFunc(a[k], func(v string) bool {
			return slices.ContainsFunc(b[k], func(w string) bool { return c.equal(t, k, v, w) })
		}) {
			return false
		}
	}
	return true
}

// equal reports whether x and y are the same value of the attribute attr
// of t, compared by the attribute's value type.
func (c *computer) equal(t types.Type, attr, x, y string) bool {
	if eq, ok := c.reg.AttrEqual(t.Name, attr); ok {
		return eq(x, y)
	}
	return x == y
}

// completeKey returns the first of keys that a carries a value for in
// every attribute.
func (a identity) completeKey(keys [][]string) ([]string, bool) {
	for _, key := range keys {
		if !slices.ContainsFunc(key, func(k string) bool { return len(a[k]) == 0 }) {
			return key, true
		}
	}
	return nil, false
}

func identityAttr(t types.Type, name string) bool {
	return slices.ContainsFunc(t.Identity, func(key []string) bool { return slices.Contains(key, name) })
}

func (c *computer) fragmentID(id graph.ID) error {
	if id == "" {
		return fmt.Errorf("fragment element: %w", graph.ErrEmptyID)
	}
	if c.seen[id] {
		return fmt.Errorf("fragment element %q: %w", id, graph.ErrDuplicateID)
	}
	c.seen[id] = true
	return nil
}

func (c *computer) node(e importer.NodeEntry) error {
	n := e.Node
	if err := c.fragmentID(n.ID); err != nil {
		return err
	}
	t, ok := c.reg.NodeType(n.Type)
	if !ok {
		return fmt.Errorf("fragment node %q: %w: no node type %q", n.ID, graph.ErrUndefinedType, n.Type)
	}
	match, id, _, err := c.match(n.ID, t, e.Attrs, c.nodesOfType(t.Name))
	if err != nil {
		return err
	}
	if match == "" {
		if err := c.checkNew(n.ID, t, n.Layer, e.Attrs); err != nil {
			return err
		}
		n.ID = c.newID(t, id)
		c.p.IDs[e.Node.ID] = n.ID
		c.p.Nodes = append(c.p.Nodes, NodeChange{From: e.Node.ID, New: true, Node: n, Attrs: slices.Clone(e.Attrs)})
		return nil
	}
	if err := c.checkRequired(n.ID, match, t, e.Attrs); err != nil {
		return err
	}
	existing, _ := c.g.Node(match)
	c.p.IDs[n.ID] = match
	by, contra := c.contradictions(t, match, e.Attrs)
	c.p.Nodes = append(c.p.Nodes, NodeChange{From: n.ID, Node: existing, Attrs: c.changed(match, e.Attrs), MatchedBy: by, Contradicts: contra})
	return nil
}

func (c *computer) link(e importer.LinkEntry) error {
	l := e.Link
	if err := c.fragmentID(l.ID); err != nil {
		return err
	}
	t, ok := c.reg.LinkType(l.Type)
	if !ok {
		return fmt.Errorf("fragment link %q: %w: no link type %q", l.ID, graph.ErrUndefinedType, l.Type)
	}
	for _, end := range []*graph.ID{&l.A, &l.B} {
		mapped, ok := c.nodeID(*end)
		if !ok {
			return fmt.Errorf("fragment link %q: %w: %q is no node of the fragment", l.ID, graph.ErrUnknownNode, *end)
		}
		*end = mapped
	}
	match, id, reversed, err := c.match(l.ID, t, e.Attrs, c.linksOfType(t.Name))
	if err != nil {
		return err
	}
	if match == "" {
		if err := c.checkNew(l.ID, t, l.Layer, e.Attrs); err != nil {
			return err
		}
		l.ID = c.newID(t, id)
		c.p.IDs[e.Link.ID] = l.ID
		c.p.Links = append(c.p.Links, LinkChange{From: e.Link.ID, New: true, Link: l, Attrs: slices.Clone(e.Attrs)})
		return nil
	}
	existing, _ := c.g.Link(match)
	attrs := e.Attrs
	a, b := l.A, l.B
	if reversed {
		attrs = mirrored(t.Ends, attrs)
		a, b = b, a
	}
	same := existing.A == a && existing.B == b
	if len(t.Ends) == 0 {
		same = same || existing.A == b && existing.B == a
	}
	if !same {
		return fmt.Errorf("fragment link %q matches %q: %w: fragment connects %q and %q, graph connects %q and %q",
			l.ID, match, ErrEndsDiffer, a, b, existing.A, existing.B)
	}
	if err := c.checkRequired(l.ID, match, t, attrs); err != nil {
		return err
	}
	c.p.IDs[l.ID] = match
	by, contra := c.contradictions(t, match, attrs)
	c.p.Links = append(c.p.Links, LinkChange{From: l.ID, Link: existing, Attrs: c.changed(match, attrs), MatchedBy: by, Contradicts: contra})
	return nil
}

func (c *computer) nodeID(from graph.ID) (graph.ID, bool) {
	for _, n := range c.p.Nodes {
		if n.From == from {
			return n.Node.ID, true
		}
	}
	return "", false
}

func (c *computer) ride(r importer.RidesOver) error {
	upper, ok := c.p.IDs[r.Upper]
	if !ok {
		return fmt.Errorf("fragment rides-over %q over %q: %w: %q", r.Upper, r.Lower, graph.ErrUnknownElement, r.Upper)
	}
	lower, ok := c.p.IDs[r.Lower]
	if !ok {
		return fmt.Errorf("fragment rides-over %q over %q: %w: %q", r.Upper, r.Lower, graph.ErrUnknownElement, r.Lower)
	}
	if slices.Contains(c.over(upper), lower) {
		return nil
	}
	if c.reaches(lower, upper) {
		return fmt.Errorf("fragment rides-over %q over %q: %w", r.Upper, r.Lower, graph.ErrCycle)
	}
	c.p.RidesOver = append(c.p.RidesOver, RidesOver{upper, lower})
	return nil
}

// over returns what id rides over directly, in the graph or in the plan.
func (c *computer) over(id graph.ID) []graph.ID {
	out := c.g.RidesOver(id)
	for _, r := range c.p.RidesOver {
		if r.Upper == id {
			out = append(out, r.Lower)
		}
	}
	return out
}

func (c *computer) reaches(from, to graph.ID) bool {
	seen := map[graph.ID]bool{}
	stack := []graph.ID{from}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id == to {
			return true
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		stack = append(stack, c.over(id)...)
	}
	return false
}

func (c *computer) nodesOfType(name string) []graph.ID {
	var out []graph.ID
	for _, n := range c.g.Nodes() {
		if n.Type == name {
			out = append(out, n.ID)
		}
	}
	return out
}

func (c *computer) linksOfType(name string) []graph.ID {
	var out []graph.ID
	for _, l := range c.g.Links() {
		if l.Type == name {
			out = append(out, l.ID)
		}
	}
	return out
}

// match checks attrs and returns the graph element among candidates that
// the fragment element from matches, or "" if none does, together with the
// fragment element's identity. reversed is true when the element matched
// only with its ends swapped (see types.Type.Ends).
func (c *computer) match(from graph.ID, t types.Type, attrs []graph.AttrValue, candidates []graph.ID) (_ graph.ID, _ identity, reversed bool, _ error) {
	if err := c.checkAttrs(from, t, attrs); err != nil {
		return "", nil, false, err
	}
	id := identityOf(t, attrs)
	var rev identity
	if len(t.Ends) > 0 {
		rev = identityOf(t, mirrored(t.Ends, attrs))
	}
	var chassis []string
	for _, a := range attrs {
		if a.Value != "" && a.Name == chassisAttr {
			chassis = append(chassis, a.Value)
		}
	}
	if _, ok := id.completeKey(t.Identity); !ok {
		var missing []string
		for _, k := range t.Identity[0] {
			if len(id[k]) == 0 {
				missing = append(missing, strconv.Quote(k))
			}
		}
		return "", nil, false, fmt.Errorf("fragment element %q of type %q: %w: %s", from, t.Name, ErrNoIdentity, strings.Join(missing, ", "))
	}
	for _, p := range c.planned[t.Name] {
		if c.chassisDiffer(t, p.chassis, chassis) {
			continue
		}
		if slices.ContainsFunc(t.Identity, func(key []string) bool { return c.sharesKey(t, p.id, id, key) || c.sharesKey(t, p.id, rev, key) }) {
			return "", nil, false, fmt.Errorf("fragment elements %q and %q of type %q: %w", p.from, from, t.Name, ErrDuplicateIdentity)
		}
	}
	c.planned[t.Name] = append(c.planned[t.Name], planned{from, id, chassis})
	var matches []graph.ID
	// common holds the indexes of the keys that matched every candidate
	// so far, to tell plain ambiguity from keys that disagree.
	var common []int
	for _, cand := range candidates {
		if c.chassisDiffer(t, chassis, c.graphChassis(cand)) {
			continue
		}
		gid := c.graphIdentity(cand, t)
		by := c.sharedKeys(t, id, gid)
		swapped := false
		if len(by) == 0 && rev != nil {
			by = c.sharedKeys(t, rev, gid)
			swapped = true
		}
		if len(by) == 0 {
			continue
		}
		reversed = swapped
		if len(matches) == 0 {
			common = by
		} else {
			common = slices.DeleteFunc(common, func(i int) bool { return !slices.Contains(by, i) })
		}
		matches = append(matches, cand)
	}
	switch {
	case len(matches) == 0:
		return "", id, false, nil
	case len(matches) == 1:
		return matches[0], id, reversed, nil
	case len(common) == 0:
		return "", nil, false, fmt.Errorf("fragment element %q of type %q: %w: %s", from, t.Name, ErrKeysDisagree, quoteAll(matches))
	}
	return "", nil, false, fmt.Errorf("fragment element %q of type %q: %w: %s", from, t.Name, ErrAmbiguous, quoteAll(matches))
}

func identityOf(t types.Type, attrs []graph.AttrValue) identity {
	id := identity{}
	for _, a := range attrs {
		if a.Value != "" && identityAttr(t, a.Name) {
			id[a.Name] = append(id[a.Name], a.Value)
		}
	}
	return id
}

// sharedKeys returns the indexes of the identity keys of t that a and b
// share.
func (c *computer) sharedKeys(t types.Type, a, b identity) []int {
	var by []int
	for i, key := range t.Identity {
		if c.sharesKey(t, a, b, key) {
			by = append(by, i)
		}
	}
	return by
}

// mirrored returns attrs with the names of each pair of ends swapped, so
// that a link given from its other end reads as given from this one.
func mirrored(ends [][2]string, attrs []graph.AttrValue) []graph.AttrValue {
	out := slices.Clone(attrs)
	for i, a := range out {
		for _, p := range ends {
			switch a.Name {
			case p[0]:
				out[i].Name = p[1]
			case p[1]:
				out[i].Name = p[0]
			}
		}
	}
	return out
}

func (c *computer) graphIdentity(id graph.ID, t types.Type) identity {
	out := identity{}
	for _, key := range t.Identity {
		for _, k := range key {
			if _, done := out[k]; done {
				continue
			}
			out[k] = nil
			for _, s := range []graph.State{graph.Intended, graph.Observed} {
				if v, ok := c.g.Attr(id, s, k); ok && v.Value != "" {
					out[k] = append(out[k], v.Value)
				}
			}
		}
	}
	return out
}

func (c *computer) checkAttrs(from graph.ID, t types.Type, attrs []graph.AttrValue) error {
	given := map[graph.AttrValue]bool{}
	for _, a := range attrs {
		if a.State != graph.Intended && a.State != graph.Observed {
			return fmt.Errorf("attribute %q of fragment element %q: %w: %q", a.Name, from, graph.ErrInvalidState, a.State)
		}
		if a.Source == "" {
			return fmt.Errorf("attribute %q of fragment element %q: %w", a.Name, from, graph.ErrNoSource)
		}
		check, ok := c.reg.AttrCheck(t.Name, a.Name)
		if !ok {
			return fmt.Errorf("attribute %q of fragment element %q: %w: type %q does not declare it", a.Name, from, graph.ErrUndeclaredAttribute, t.Name)
		}
		if err := check(a.Value); err != nil && a.State == graph.Intended {
			return fmt.Errorf("attribute %q of fragment element %q: %w: %w", a.Name, from, graph.ErrInvalidValue, err)
		}
		k := graph.AttrValue{Name: a.Name, State: a.State}
		if given[k] {
			return fmt.Errorf("attribute %q of fragment element %q: %w: %s", a.Name, from, graph.ErrDuplicateValue, a.State)
		}
		given[k] = true
	}
	return nil
}

func (c *computer) checkNew(from graph.ID, t types.Type, layer graph.Layer, attrs []graph.AttrValue) error {
	if !layer.Valid() {
		return fmt.Errorf("fragment element %q: %w: %q", from, graph.ErrInvalidLayer, layer)
	}
	if layer != t.Layer {
		return fmt.Errorf("fragment element %q: %w: on %s, type %q is on %s", from, graph.ErrLayerMismatch, layer, t.Name, t.Layer)
	}
	return c.checkRequired(from, "", t, attrs)
}

// checkRequired reports ErrMissingRequired when the element that the
// fragment element from gives attrs would be left without a value that is
// not empty for an attribute t marks as required. A value in attrs replaces
// the value of the graph element id in the same state; id is "" for a new
// element.
func (c *computer) checkRequired(from, id graph.ID, t types.Type, attrs []graph.AttrValue) error {
	for _, name := range c.reg.Required(t.Name) {
		filled := false
		for _, s := range []graph.State{graph.Intended, graph.Observed} {
			i := slices.IndexFunc(attrs, func(a graph.AttrValue) bool { return a.Name == name && a.State == s })
			if i >= 0 {
				filled = filled || attrs[i].Value != ""
			} else if v, ok := c.g.Attr(id, s, name); ok {
				filled = filled || v.Value != ""
			}
		}
		if !filled {
			return fmt.Errorf("fragment element %q: %w: %q of type %q", from, graph.ErrMissingRequired, name, t.Name)
		}
	}
	return nil
}

// contradictions returns the first identity key by which the fragment
// element giving attrs matches the graph element id, and the values of
// attrs for an attribute of a key it does not match by that replace a
// different value that is not empty in the same state.
func (c *computer) contradictions(t types.Type, id graph.ID, attrs []graph.AttrValue) ([]string, []graph.AttrValue) {
	fid := identityOf(t, attrs)
	gid := c.graphIdentity(id, t)
	var matched [][]string
	for _, key := range t.Identity {
		if c.sharesKey(t, fid, gid, key) {
			matched = append(matched, key)
		}
	}
	if len(matched) == 0 {
		return nil, nil
	}
	var out []graph.AttrValue
	for _, a := range attrs {
		if a.Value == "" || !identityAttr(t, a.Name) || slices.ContainsFunc(matched, func(key []string) bool { return slices.Contains(key, a.Name) }) {
			continue
		}
		if v, ok := c.g.Attr(id, a.State, a.Name); ok && v.Value != "" && !c.equal(t, a.Name, v.Value, a.Value) {
			out = append(out, a)
		}
	}
	return slices.Clone(matched[0]), out
}

// changed returns the values of attrs that differ in value or source from
// what the graph element id holds.
func (c *computer) changed(id graph.ID, attrs []graph.AttrValue) []graph.AttrValue {
	var out []graph.AttrValue
	for _, a := range attrs {
		if v, ok := c.g.Attr(id, a.State, a.Name); ok && v.Value == a.Value && v.Source == a.Source {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (c *computer) newID(t types.Type, id identity) graph.ID {
	key, _ := id.completeKey(t.Identity)
	values := make([]string, len(key))
	for i, k := range key {
		values[i] = id[k][0]
	}
	base := NewID(t.Name, values...)
	for n := 1; ; n++ {
		cand := base
		if n > 1 {
			cand = graph.ID(string(base) + "#" + strconv.Itoa(n))
		}
		_, isNode := c.g.Node(cand)
		_, isLink := c.g.Link(cand)
		if !isNode && !isLink && !c.taken[cand] {
			c.taken[cand] = true
			return cand
		}
	}
}

// NewID returns the ID Compute gives a new element of type typeName whose
// identity key has the given values, in the order the key names its
// attributes. Compute uses the first key of the type that the element
// gives completely, so a switch whose type has the keys [hostname] and
// [serial] and that is first seen with a serial only gets an ID from its
// serial. The ID is the type name, a colon and the values joined by slashes, each part
// query-escaped, such as "router:core1" or
// "ethernet-link:core1/eth0/core2/eth0". Escaping keeps colons and slashes
// inside names from making two identities look alike. When that ID is
// already taken in the graph, Compute appends "#2", "#3" and so on; "#"
// never occurs unescaped in NewID's result.
func NewID(typeName string, values ...string) graph.ID {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = url.QueryEscape(v)
	}
	return graph.ID(url.QueryEscape(typeName) + ":" + strings.Join(parts, "/"))
}

// Apply makes the changes p lists in g: first the nodes, then the links,
// then the rides-over relations, each in fragment order. A new element is
// added with its values in one change; a matched one gets its values
// through SetAttr. Then it removes what p removes: the rides-over
// relations, then the links, then the nodes.
//
// p must come from Compute on g with no change to g in between. Apply
// first checks that every element p adds is still absent and every element
// p changes or removes still present, and returns ErrStale without changing g if not.
// An error after that, which only a change to g since Compute can cause,
// leaves the changes made so far in g, because the graph has no rollback;
// the error names the step that failed.
func Apply(g *graph.Graph, p Plan) error {
	for _, n := range p.Nodes {
		if err := present(g, n.Node.ID, !n.New); err != nil {
			return err
		}
	}
	for _, l := range p.Links {
		if err := present(g, l.Link.ID, !l.New); err != nil {
			return err
		}
	}
	for _, id := range slices.Concat(p.RemoveNodes, p.RemoveLinks) {
		if err := present(g, id, true); err != nil {
			return err
		}
	}
	for _, n := range p.Nodes {
		node := n.Node
		node.Source = cmp.Or(node.Source, p.Source)
		if err := apply(g, n.New, n.Node.ID, n.Attrs, func() error { return g.AddNode(node, n.Attrs...) }); err != nil {
			return fmt.Errorf("apply node %q (fragment %q): %w", n.Node.ID, n.From, err)
		}
	}
	for _, l := range p.Links {
		link := l.Link
		link.Source = cmp.Or(link.Source, p.Source)
		if err := apply(g, l.New, l.Link.ID, l.Attrs, func() error { return g.AddLink(link, l.Attrs...) }); err != nil {
			return fmt.Errorf("apply link %q (fragment %q): %w", l.Link.ID, l.From, err)
		}
	}
	for _, r := range p.RidesOver {
		if err := g.AddRidesOver(r.Upper, r.Lower, p.Source); err != nil {
			return fmt.Errorf("apply rides-over: %w", err)
		}
	}
	for _, r := range p.RemoveRidesOver {
		if err := g.RemoveRidesOver(r.Upper, r.Lower, p.Source); err != nil {
			return fmt.Errorf("apply removal: %w", err)
		}
	}
	for _, id := range p.RemoveLinks {
		if err := g.RemoveLink(id, p.Source); err != nil {
			return fmt.Errorf("apply removal: %w", err)
		}
	}
	for _, id := range p.RemoveNodes {
		if err := g.RemoveNode(id, p.Source); err != nil {
			return fmt.Errorf("apply removal: %w", err)
		}
	}
	return nil
}

func present(g *graph.Graph, id graph.ID, want bool) error {
	_, isNode := g.Node(id)
	_, isLink := g.Link(id)
	if (isNode || isLink) != want {
		if want {
			return fmt.Errorf("%w: %q is gone", ErrStale, id)
		}
		return fmt.Errorf("%w: %q is taken", ErrStale, id)
	}
	return nil
}

func apply(g *graph.Graph, isNew bool, id graph.ID, attrs []graph.AttrValue, add func() error) error {
	if isNew {
		return add()
	}
	for _, a := range attrs {
		if err := g.SetAttr(id, a.State, a.Name, a.Value, a.Source); err != nil {
			return err
		}
	}
	return nil
}

func quoteAll(ids []graph.ID) string {
	q := make([]string, len(ids))
	for i, id := range ids {
		q[i] = strconv.Quote(string(id))
	}
	return strings.Join(q, ", ")
}
