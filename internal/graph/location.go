package graph

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Level is the rank of a location in the hierarchy region > site >
// building > room > rack.
type Level string

const (
	Region   Level = "region"
	Site     Level = "site"
	Building Level = "building"
	Room     Level = "room"
	Rack     Level = "rack"
)

var levels = []Level{Region, Site, Building, Room, Rack}

var (
	// ErrInvalidLevel reports a location level that is missing or not one of
	// Levels.
	ErrInvalidLevel = errors.New("invalid level")
	// ErrInvalidParent reports a location whose parent is not exactly one
	// level above it, or a region with a parent.
	ErrInvalidParent = errors.New("invalid parent")
	// ErrUnknownLocation reports an identifier that is not a location in the
	// graph.
	ErrUnknownLocation = errors.New("unknown location")
)

// Levels returns all location levels, outermost first.
func Levels() []Level { return slices.Clone(levels) }

// Valid reports whether l is one of Levels.
func (l Level) Valid() bool { return slices.Contains(levels, l) }

// Location is a place where nodes stand. Locations have their own
// namespace: a location may carry the same ID as a node or link.
type Location struct {
	ID ID
	// Name is what people call the location, such as "Frankfurt 1". It
	// may be empty: locations recorded before names existed have none.
	Name  string
	Level Level
	// Parent is the location one level above, such as the site of a
	// building. A region has no parent.
	Parent ID
	// Source names who added the location, as for Node.
	Source string
}

// AddLocation stores loc. loc.Source records who added it; an empty one is
// stored as UnknownSource. It stores nothing and returns ErrEmptyID or
// ErrDuplicateID when loc's identifier is empty or taken by another
// location, ErrInvalidLevel when loc has no level or an unknown one,
// ErrUnknownLocation when its parent is not a location in the graph, or
// ErrInvalidParent when a region has a parent or another level lacks a
// parent exactly one level above it.
func (g *Graph) AddLocation(loc Location) error {
	if loc.ID == "" {
		return fmt.Errorf("location: %w", ErrEmptyID)
	}
	if _, ok := g.locations[loc.ID]; ok {
		return fmt.Errorf("location %q: %w", loc.ID, ErrDuplicateID)
	}
	i := slices.Index(levels, loc.Level)
	if i < 0 {
		return fmt.Errorf("location %q: %w: %q", loc.ID, ErrInvalidLevel, loc.Level)
	}
	if i == 0 {
		if loc.Parent != "" {
			return fmt.Errorf("location %q: %w: a region has no parent", loc.ID, ErrInvalidParent)
		}
	} else {
		if loc.Parent == "" {
			return fmt.Errorf("location %q: %w: a %s needs a %s", loc.ID, ErrInvalidParent, loc.Level, levels[i-1])
		}
		parent, ok := g.locations[loc.Parent]
		if !ok {
			return fmt.Errorf("location %q: %w: %q", loc.ID, ErrUnknownLocation, loc.Parent)
		}
		if parent.Level != levels[i-1] {
			return fmt.Errorf("location %q: %w: a %s belongs in a %s, not in %s %q",
				loc.ID, ErrInvalidParent, loc.Level, levels[i-1], parent.Level, parent.ID)
		}
	}
	loc.Source = sourceOr(loc.Source)
	g.commit(change{kind: locationAdded, at: g.changeTime(), location: loc})
	return nil
}

// Place puts the node id into the location loc and records source as who
// placed it; an empty source is stored as UnknownSource. A node is in at
// most one location: placing a placed node again moves it and records the
// new source. Placing it where it already is changes nothing, not even the
// source. It stores nothing and returns ErrUnknownNode
// when id is not a node in the graph or ErrUnknownLocation when loc is not
// a location in the graph.
func (g *Graph) Place(id, loc ID, source string) error {
	if _, ok := g.nodes[id]; !ok {
		return fmt.Errorf("place %q in %q: %w: %q", id, loc, ErrUnknownNode, id)
	}
	if _, ok := g.locations[loc]; !ok {
		return fmt.Errorf("place %q in %q: %w: %q", id, loc, ErrUnknownLocation, loc)
	}
	if g.placed[id] == loc {
		return nil
	}
	g.commit(change{kind: nodePlaced, at: g.changeTime(), id: id, place: loc, source: sourceOr(source)})
	return nil
}

// Location returns the location with the given ID.
func (g *Graph) Location(id ID) (Location, bool) {
	l, ok := g.locations[id]
	return l, ok
}

// Locations returns all locations ordered by ID.
func (g *Graph) Locations() []Location {
	return slices.SortedFunc(maps.Values(g.locations), func(a, b Location) int { return cmp.Compare(a.ID, b.ID) })
}

// LocationOf returns the location the node id is placed in.
func (g *Graph) LocationOf(id ID) (Location, bool) {
	loc, ok := g.placed[id]
	if !ok {
		return Location{}, false
	}
	return g.locations[loc], true
}

// PlacementSource returns who placed the node id in its current location,
// and false when id is placed nowhere.
func (g *Graph) PlacementSource(id ID) (string, bool) {
	src, ok := g.placeSource[id]
	return src, ok
}

// NodesIn returns the nodes placed in the location loc or in any location
// below it, such as the rooms and racks of a site, ordered by ID.
func (g *Graph) NodesIn(loc ID) []ID {
	children := map[ID][]ID{}
	for _, l := range g.locations {
		if l.Parent != "" {
			children[l.Parent] = append(children[l.Parent], l.ID)
		}
	}
	nodes := map[ID]struct{}{}
	// seen guards against a parent cycle, which Replay does not rule out
	// in a stored history.
	seen := map[ID]bool{loc: true}
	for queue := []ID{loc}; len(queue) > 0; queue = queue[1:] {
		for id := range g.inside[queue[0]] {
			nodes[id] = struct{}{}
		}
		for _, c := range children[queue[0]] {
			if !seen[c] {
				seen[c] = true
				queue = append(queue, c)
			}
		}
	}
	return sortedKeys(nodes)
}

func (g *Graph) place(id, loc ID, source string) {
	if old, ok := g.placed[id]; ok {
		delete(g.inside[old], id)
	}
	g.placed[id] = loc
	g.placeSource[id] = source
	addEdge(g.inside, loc, id)
}
