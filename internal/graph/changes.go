package graph

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// ChangeKind says whether a change added, changed or removed its subject.
type ChangeKind string

const (
	Added   ChangeKind = "added"
	Changed ChangeKind = "changed"
	Removed ChangeKind = "removed"
)

// Subject says what a change is about.
type Subject string

const (
	SubjectNode      Subject = "node"
	SubjectLink      Subject = "link"
	SubjectRidesOver Subject = "rides-over"
	SubjectValue     Subject = "value"
	SubjectLocation  Subject = "location"
	// SubjectPlacement is a node placed in or moved to a location.
	SubjectPlacement Subject = "placement"
	// SubjectType is a node or link given another type.
	SubjectType Subject = "type"
)

// Change is one recorded modification of the graph, as Changes lists it.
// Fields that do not apply to the subject are left empty.
type Change struct {
	Kind    ChangeKind
	Subject Subject
	At      time.Time
	// Source names the importer, collector or person that made the change:
	// the source the node, link, rides-over relation, location, placement,
	// type or value was added, changed or removed with. It is UnknownSource
	// for changes made before netmap recorded their source.
	Source string
	// ID is the node or link for a node, link, value or type, the upper element
	// for rides-over, the location for a location, and the node for a
	// placement.
	ID ID
	// Lower is the element ID rides over.
	Lower ID
	// Name and State name the attribute of a value.
	Name  string
	State State
	// Old and New are the value before and after the change for a value,
	// the location before and after for a placement, and the type before
	// and after for a type. Old is empty for
	// Added and New for Removed.
	Old, New string
}

// Changes returns every change recorded after from and at or before to,
// so that applying them to At(from) gives At(to). A node or link added
// with initial values is listed first, followed by one added value for
// each initial value, ordered by attribute name and then state. A value
// set several times in the interval is listed each time, not as one net
// change. A removed node or link is listed first, followed by one removed
// value for each value it held, ordered like added ones, and for a node by
// its removed placement. A node or link given another type is listed as a
// changed type. The values and placement removed with a node or link
// carry the source of its removal. The result is ordered by time and, within the same time, by the
// order the changes were made. It is empty when from is not before to.
func (g *Graph) Changes(from, to time.Time) []Change {
	var out []Change
	values := map[ID]map[attrKey]Value{}
	placed := map[ID]ID{}
	typeOf := map[ID]string{}
	for _, c := range g.history {
		in := c.at.After(from) && !c.at.After(to)
		switch c.kind {
		case nodeAdded, linkAdded:
			id, subject, source := c.node.ID, SubjectNode, c.node.Source
			if c.kind == linkAdded {
				id, subject, source = c.link.ID, SubjectLink, c.link.Source
			}
			typeOf[id] = c.node.Type
			if c.kind == linkAdded {
				typeOf[id] = c.link.Type
			}
			if c.attrs != nil {
				values[id] = maps.Clone(c.attrs)
			}
			if in {
				out = append(out, Change{Kind: Added, Subject: subject, At: c.at, Source: source, ID: id})
				out = append(out, initialValues(id, c.at, c.attrs)...)
			}
		case attrSet:
			old, had := values[c.id][c.key]
			if values[c.id] == nil {
				values[c.id] = map[attrKey]Value{}
			}
			values[c.id][c.key] = c.value
			if in {
				ch := Change{Kind: Added, Subject: SubjectValue, At: c.at, Source: c.value.Source, ID: c.id,
					Name: c.key.name, State: c.key.state, New: c.value.Value}
				if had {
					ch.Kind, ch.Old = Changed, old.Value
				}
				out = append(out, ch)
			}
		case rideAdded:
			if in {
				out = append(out, Change{Kind: Added, Subject: SubjectRidesOver, At: c.at, Source: c.source, ID: c.upper, Lower: c.lower})
			}
		case locationAdded:
			if in {
				out = append(out, Change{Kind: Added, Subject: SubjectLocation, At: c.at, Source: c.location.Source, ID: c.location.ID})
			}
		case nodePlaced:
			old, had := placed[c.id]
			placed[c.id] = c.place
			if in {
				ch := Change{Kind: Added, Subject: SubjectPlacement, At: c.at, Source: c.source, ID: c.id, New: string(c.place)}
				if had {
					ch.Kind, ch.Old = Changed, string(old)
				}
				out = append(out, ch)
			}
		case nodeRemoved, linkRemoved:
			subject := SubjectNode
			if c.kind == linkRemoved {
				subject = SubjectLink
			}
			if in {
				out = append(out, Change{Kind: Removed, Subject: subject, At: c.at, Source: c.source, ID: c.id})
				out = append(out, removedValues(c.id, c.at, c.source, values[c.id])...)
				if loc, ok := placed[c.id]; ok {
					out = append(out, Change{Kind: Removed, Subject: SubjectPlacement, At: c.at, Source: c.source, ID: c.id, Old: string(loc)})
				}
			}
			delete(values, c.id)
			delete(placed, c.id)
			delete(typeOf, c.id)
		case typeChanged:
			if in {
				out = append(out, Change{Kind: Changed, Subject: SubjectType, At: c.at, Source: c.source, ID: c.id,
					Old: typeOf[c.id], New: c.typeName})
			}
			typeOf[c.id] = c.typeName
		case rideRemoved:
			if in {
				out = append(out, Change{Kind: Removed, Subject: SubjectRidesOver, At: c.at, Source: c.source, ID: c.upper, Lower: c.lower})
			}
		case attrRemoved:
			old := values[c.id][c.key]
			delete(values[c.id], c.key)
			if in {
				out = append(out, Change{Kind: Removed, Subject: SubjectValue, At: c.at, Source: c.source, ID: c.id,
					Name: c.key.name, State: c.key.state, Old: old.Value})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Change) int { return a.At.Compare(b.At) })
	return out
}

func initialValues(id ID, at time.Time, attrs map[attrKey]Value) []Change {
	out := make([]Change, 0, len(attrs))
	for k, v := range attrs {
		out = append(out, Change{Kind: Added, Subject: SubjectValue, At: at, Source: v.Source, ID: id,
			Name: k.name, State: k.state, New: v.Value})
	}
	sortValueChanges(out)
	return out
}

func removedValues(id ID, at time.Time, source string, attrs map[attrKey]Value) []Change {
	out := make([]Change, 0, len(attrs))
	for k, v := range attrs {
		out = append(out, Change{Kind: Removed, Subject: SubjectValue, At: at, Source: source, ID: id,
			Name: k.name, State: k.state, Old: v.Value})
	}
	sortValueChanges(out)
	return out
}

func sortValueChanges(out []Change) {
	slices.SortFunc(out, func(a, b Change) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), stateRank(a.State)-stateRank(b.State))
	})
}
