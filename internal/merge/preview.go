package merge

import (
	"cmp"
	"slices"

	"github.com/praetorianer777/netmap/internal/graph"
)

// Action says what applying a plan does to an element, a value or a
// rides-over relation.
type Action string

const (
	// Add adds an element, a value the element does not hold yet, or a
	// rides-over relation.
	Add Action = "add"
	// Change replaces a value with a different one. For an element it means
	// that some of its values are added or replaced.
	Change Action = "change"
	// ChangeSource keeps a value but records a different source for it.
	ChangeSource Action = "change-source"
	// Remove takes an element, a value or a relation away: an element or
	// relation that only the import's source reported before and that the
	// import no longer contains, together with the element's values.
	Remove Action = "remove"
)

// Preview lists what applying a plan would change in the graph, for a
// person to check before the import is applied. Elements are ordered by
// graph ID, values by attribute name and then state (intended first),
// rides-over relations by upper and then lower ID. Elements the plan
// matches but leaves unchanged are left out.
type Preview struct {
	Nodes     []ElementPreview   `json:"nodes"`
	Links     []ElementPreview   `json:"links"`
	RidesOver []RidesOverPreview `json:"ridesOver"`
}

// ElementPreview is a node or link that applying a plan adds (Add),
// whose values it changes (Change) or that it removes (Remove).
type ElementPreview struct {
	Action Action   `json:"action"`
	ID     graph.ID `json:"id"`
	// From is the element's ID in the fragment, empty for Remove.
	From  graph.ID    `json:"from"`
	Type  string      `json:"type"`
	Layer graph.Layer `json:"layer"`
	// A and B are the graph IDs of a link's ends; they are empty for a node.
	A graph.ID `json:"a,omitempty"`
	B graph.ID `json:"b,omitempty"`
	// MatchedBy names the attributes of the identity key by which an
	// element the import changes was recognised; it is empty for Add.
	MatchedBy []string       `json:"matchedBy,omitempty"`
	Values    []ValuePreview `json:"values"`
}

// ValuePreview is one attribute value that applying a plan sets. Old is
// what the graph holds now and is nil for Add; New is what the plan sets
// and would be nil for Remove.
type ValuePreview struct {
	Action Action        `json:"action"`
	Name   string        `json:"name"`
	State  graph.State   `json:"state"`
	Old    *SourcedValue `json:"old,omitempty"`
	New    *SourcedValue `json:"new,omitempty"`
	// ContradictsIdentity marks a Change of an attribute of another identity
	// key than MatchedBy: the import says the element is the one stored but
	// gives a different value for something that also identifies it, such
	// as another serial number, which can mean a replaced device or a wrong
	// record.
	ContradictsIdentity bool `json:"contradictsIdentity,omitempty"`
}

// SourcedValue is a value together with the importer, collector or person
// that supplied it.
type SourcedValue struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}

// RidesOverPreview is a rides-over relation that applying a plan adds or
// removes.
type RidesOverPreview struct {
	Action Action   `json:"action"`
	Upper  graph.ID `json:"upper"`
	Lower  graph.ID `json:"lower"`
}

// Empty reports whether the preview lists no change.
func (p Preview) Empty() bool {
	return len(p.Nodes) == 0 && len(p.Links) == 0 && len(p.RidesOver) == 0
}

// Preview describes what applying p to g would change, without changing
// g. Old values are read from g as it is now, so g should be the graph p
// was computed on. A value g already holds with the same value and source
// is left out.
func (p Plan) Preview(g *graph.Graph) Preview {
	out := Preview{Nodes: []ElementPreview{}, Links: []ElementPreview{}, RidesOver: []RidesOverPreview{}}
	for _, n := range p.Nodes {
		if e, ok := preview(g, n.New, n.Node.ID, n.Attrs, n.Contradicts); ok {
			e.From, e.Type, e.Layer, e.MatchedBy = n.From, n.Node.Type, n.Node.Layer, n.MatchedBy
			out.Nodes = append(out.Nodes, e)
		}
	}
	for _, l := range p.Links {
		if e, ok := preview(g, l.New, l.Link.ID, l.Attrs, l.Contradicts); ok {
			e.From, e.Type, e.Layer, e.A, e.B, e.MatchedBy = l.From, l.Link.Type, l.Link.Layer, l.Link.A, l.Link.B, l.MatchedBy
			out.Links = append(out.Links, e)
		}
	}
	for _, r := range p.RidesOver {
		out.RidesOver = append(out.RidesOver, RidesOverPreview{Action: Add, Upper: r.Upper, Lower: r.Lower})
	}
	for _, id := range p.RemoveNodes {
		if n, ok := g.Node(id); ok {
			out.Nodes = append(out.Nodes, removed(g, id, n.Type, n.Layer))
		}
	}
	for _, id := range p.RemoveLinks {
		if l, ok := g.Link(id); ok {
			e := removed(g, id, l.Type, l.Layer)
			e.A, e.B = l.A, l.B
			out.Links = append(out.Links, e)
		}
	}
	for _, r := range p.RemoveRidesOver {
		out.RidesOver = append(out.RidesOver, RidesOverPreview{Action: Remove, Upper: r.Upper, Lower: r.Lower})
	}
	byID := func(a, b ElementPreview) int { return cmp.Compare(a.ID, b.ID) }
	slices.SortFunc(out.Nodes, byID)
	slices.SortFunc(out.Links, byID)
	slices.SortFunc(out.RidesOver, func(a, b RidesOverPreview) int {
		return cmp.Or(cmp.Compare(a.Upper, b.Upper), cmp.Compare(a.Lower, b.Lower))
	})
	return out
}

func preview(g *graph.Graph, isNew bool, id graph.ID, attrs, contradicts []graph.AttrValue) (ElementPreview, bool) {
	e := ElementPreview{Action: Change, ID: id, Values: []ValuePreview{}}
	if isNew {
		e.Action = Add
	}
	for _, a := range attrs {
		v := ValuePreview{Action: Add, Name: a.Name, State: a.State, New: &SourcedValue{a.Value, a.Source}}
		if old, ok := g.Attr(id, a.State, a.Name); ok && !isNew {
			switch {
			case old.Value != a.Value:
				v.Action = Change
			case old.Source != a.Source:
				v.Action = ChangeSource
			default:
				continue
			}
			v.Old = &SourcedValue{old.Value, old.Source}
			v.ContradictsIdentity = v.Action == Change && slices.Contains(contradicts, a)
		}
		e.Values = append(e.Values, v)
	}
	slices.SortFunc(e.Values, func(a, b ValuePreview) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), stateOrder(a.State)-stateOrder(b.State))
	})
	return e, isNew || len(e.Values) > 0
}

func removed(g *graph.Graph, id graph.ID, typ string, layer graph.Layer) ElementPreview {
	e := ElementPreview{Action: Remove, ID: id, Type: typ, Layer: layer, Values: []ValuePreview{}}
	for _, v := range g.Attrs(id) {
		e.Values = append(e.Values, ValuePreview{Action: Remove, Name: v.Name, State: v.State, Old: &SourcedValue{v.Value.Value, v.Source}})
	}
	return e
}

func stateOrder(s graph.State) int {
	if s == graph.Intended {
		return 0
	}
	return 1
}
