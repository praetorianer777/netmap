package merge

import (
	"slices"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/types"
)

// ComputeFrom is Compute for a fragment that source, such as a host, a
// cluster or a discovery job, reported. The plan records source and, when
// source is not empty, also removes what source reported before and the
// fragment no longer contains:
//
//   - a node or link that source added, whose every value comes from
//     source, that is placed nowhere or placed by source, and that no
//     element of the fragment matches;
//   - a rides-over relation that source recorded and that the fragment does
//     not give.
//
// Anything another source also reports, such as a value it set or a
// rides-over relation it recorded, keeps the element, and so does a
// placement by hand. A node at which a link ends that stays, or an element
// that takes part in a rides-over relation that stays, stays as well.
func ComputeFrom(g *graph.Graph, reg *types.Registry, frag importer.Fragment, source string) (Plan, error) {
	p, err := Compute(g, reg, frag)
	if err != nil {
		return Plan{}, err
	}
	p.Source = source
	if source != "" {
		p.removals(g, frag)
	}
	return p, nil
}

func (p *Plan) removals(g *graph.Graph, frag importer.Fragment) {
	reported := map[graph.ID]bool{}
	for _, id := range p.IDs {
		reported[id] = true
	}
	reportedRides := map[RidesOver]bool{}
	for _, r := range frag.RidesOver {
		reportedRides[RidesOver{p.IDs[r.Upper], p.IDs[r.Lower]}] = true
	}

	gone := map[graph.ID]bool{}
	for _, n := range g.Nodes() {
		if !reported[n.ID] && p.onlySource(g, n.ID, n.Source) {
			gone[n.ID] = true
		}
	}
	for _, l := range g.Links() {
		if !reported[l.ID] && p.onlySource(g, l.ID, l.Source) {
			gone[l.ID] = true
		}
	}

	var stays []graph.ID
	for _, n := range g.Nodes() {
		for _, lower := range g.RidesOver(n.ID) {
			p.ride(g, n.ID, lower, reportedRides, &stays)
		}
	}
	for _, l := range g.Links() {
		for _, lower := range g.RidesOver(l.ID) {
			p.ride(g, l.ID, lower, reportedRides, &stays)
		}
	}
	for _, id := range stays {
		delete(gone, id)
	}
	for _, l := range g.Links() {
		if !gone[l.ID] {
			delete(gone, l.A)
			delete(gone, l.B)
		}
	}

	for _, l := range g.Links() {
		if gone[l.ID] {
			p.RemoveLinks = append(p.RemoveLinks, l.ID)
		}
	}
	for _, n := range g.Nodes() {
		if gone[n.ID] {
			p.RemoveNodes = append(p.RemoveNodes, n.ID)
		}
	}
}

// ride adds the relation that upper rides over lower to p's removals when
// p's source alone recorded it and the fragment no longer gives it, and
// adds both ends to stays otherwise.
func (p *Plan) ride(g *graph.Graph, upper, lower graph.ID, reported map[RidesOver]bool, stays *[]graph.ID) {
	r := RidesOver{upper, lower}
	if src, _ := g.RidesOverSource(upper, lower); src == p.Source && !reported[r] {
		p.RemoveRidesOver = append(p.RemoveRidesOver, r)
		return
	}
	*stays = append(*stays, upper, lower)
}

// onlySource reports whether the element id, added by added, is known only
// through p's source.
func (p *Plan) onlySource(g *graph.Graph, id graph.ID, added string) bool {
	if added != p.Source {
		return false
	}
	if _, placed := g.LocationOf(id); placed {
		if src, _ := g.PlacementSource(id); src != p.Source {
			return false
		}
	}
	return !slices.ContainsFunc(g.Attrs(id), func(v graph.NamedValue) bool { return v.Source != p.Source })
}
