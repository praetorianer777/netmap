package graph

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestNodeLocation(t *testing.T) {
	req.Verifies(t, "NETMAP-R18")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t2 := t1.Add(24 * time.Hour)
	clock := t1
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }

	for _, loc := range []Location{
		{ID: "eu", Level: Region},
		{ID: "fra1", Level: Site, Parent: "eu"},
		{ID: "fra1-b1", Level: Building, Parent: "fra1"},
		{ID: "fra1-b1-r1", Level: Room, Parent: "fra1-b1"},
		{ID: "rack-a", Level: Rack, Parent: "fra1-b1-r1"},
		{ID: "rack-b", Level: Rack, Parent: "fra1-b1-r1"},
	} {
		mustAddLocation(t, g, loc)
	}
	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw3", Layer: Physical})
	mustAddNode(t, g, Node{ID: "fra1", Layer: L3})

	t.Run("locations form the hierarchy region, site, building, room and rack", func(t *testing.T) {
		if got, want := Levels(), []Level{Region, Site, Building, Room, Rack}; !slices.Equal(got, want) {
			t.Errorf("Levels() = %v, want %v", got, want)
		}
		if got, ok := g.Location("rack-a"); !ok || got != (Location{ID: "rack-a", Level: Rack, Parent: "fra1-b1-r1", Source: UnknownSource}) {
			t.Errorf("Location(rack-a) = %+v, %v", got, ok)
		}
		if got, ok := g.Location("fra1"); !ok || got.Level != Site {
			t.Errorf("Location(fra1) = %+v, %v; a node with the same ID must not hide the site", got, ok)
		}
		var ids []ID
		for _, l := range g.Locations() {
			ids = append(ids, l.ID)
		}
		if want := []ID{"eu", "fra1", "fra1-b1", "fra1-b1-r1", "rack-a", "rack-b"}; !slices.Equal(ids, want) {
			t.Errorf("Locations() = %v, want %v", ids, want)
		}
	})

	t.Run("invalid locations are rejected", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			loc  Location
			want error
		}{
			{"empty identifier", Location{Level: Region}, ErrEmptyID},
			{"identifier of another location", Location{ID: "fra1", Level: Region}, ErrDuplicateID},
			{"missing level", Location{ID: "x"}, ErrInvalidLevel},
			{"unknown level", Location{ID: "x", Level: "floor", Parent: "fra1-b1"}, ErrInvalidLevel},
			{"region with a parent", Location{ID: "x", Level: Region, Parent: "eu"}, ErrInvalidParent},
			{"site without a region", Location{ID: "x", Level: Site}, ErrInvalidParent},
			{"rack directly in a site", Location{ID: "x", Level: Rack, Parent: "fra1"}, ErrInvalidParent},
			{"building in a building", Location{ID: "x", Level: Building, Parent: "fra1-b1"}, ErrInvalidParent},
			{"site in a rack", Location{ID: "x", Level: Site, Parent: "rack-a"}, ErrInvalidParent},
			{"unknown parent", Location{ID: "x", Level: Site, Parent: "us"}, ErrUnknownLocation},
			{"node as parent", Location{ID: "x", Level: Building, Parent: "sw1"}, ErrUnknownLocation},
		} {
			if err := g.AddLocation(tc.loc); !errors.Is(err, tc.want) {
				t.Errorf("%s: AddLocation(%+v) = %v, want %v", tc.name, tc.loc, err, tc.want)
			}
		}
		if _, ok := g.Location("x"); ok {
			t.Error("a rejected location was stored")
		}
	})

	t.Run("a node is in at most one location and placing it again moves it", func(t *testing.T) {
		if _, ok := g.LocationOf("sw1"); ok {
			t.Error("unplaced node sw1 has a location")
		}
		mustPlace(t, g, "sw1", "rack-a")
		mustPlace(t, g, "sw2", "rack-a")
		mustPlace(t, g, "sw3", "fra1-b1-r1")
		if got, want := g.NodesIn("rack-a"), []ID{"sw1", "sw2"}; !slices.Equal(got, want) {
			t.Errorf("NodesIn(rack-a) = %v, want %v", got, want)
		}

		clock = t2
		mustPlace(t, g, "sw1", "rack-b")
		mustPlace(t, g, "sw1", "rack-b")
		if got, ok := g.LocationOf("sw1"); !ok || got.ID != "rack-b" {
			t.Errorf("LocationOf(sw1) = %+v, %v, want rack-b", got, ok)
		}
		for loc, want := range map[ID][]ID{
			"rack-a":     {"sw2"},
			"rack-b":     {"sw1"},
			"fra1-b1-r1": {"sw3"},
			"fra1":       nil,
		} {
			if got := g.NodesIn(loc); !slices.Equal(got, want) {
				t.Errorf("NodesIn(%s) = %v, want %v", loc, got, want)
			}
		}
		placements := 0
		for _, l := range g.Locations() {
			placements += len(g.NodesIn(l.ID))
		}
		if placements != 3 {
			t.Errorf("%d placements of 3 placed nodes, want one per node", placements)
		}
	})

	t.Run("placing an unknown node or in an unknown location fails", func(t *testing.T) {
		if err := g.Place("sw9", "rack-a", "user:test"); !errors.Is(err, ErrUnknownNode) {
			t.Errorf("unknown node: got %v, want ErrUnknownNode", err)
		}
		if err := g.Place("sw2", "rack-z", "user:test"); !errors.Is(err, ErrUnknownLocation) {
			t.Errorf("unknown location: got %v, want ErrUnknownLocation", err)
		}
		if err := g.Place("sw2", "sw1", "user:test"); !errors.Is(err, ErrUnknownLocation) {
			t.Errorf("node as location: got %v, want ErrUnknownLocation", err)
		}
		if got, ok := g.LocationOf("sw2"); !ok || got.ID != "rack-a" {
			t.Errorf("LocationOf(sw2) = %+v, %v after a rejected move, want rack-a", got, ok)
		}
		if _, ok := g.LocationOf("sw9"); ok {
			t.Error("unknown node sw9 has a location")
		}
	})

	t.Run("a past graph shows locations and placements as they were", func(t *testing.T) {
		if got := g.At(t1.Add(-time.Second)).Locations(); len(got) != 0 {
			t.Errorf("before the first change Locations() = %v, want none", got)
		}
		p := g.At(t1)
		if got, ok := p.LocationOf("sw1"); !ok || got.ID != "rack-a" {
			t.Errorf("At(t1).LocationOf(sw1) = %+v, %v, want rack-a", got, ok)
		}
		if got, want := p.NodesIn("rack-a"), []ID{"sw1", "sw2"}; !slices.Equal(got, want) {
			t.Errorf("At(t1).NodesIn(rack-a) = %v, want %v", got, want)
		}
		if got := p.NodesIn("rack-b"); len(got) != 0 {
			t.Errorf("At(t1).NodesIn(rack-b) = %v, want none", got)
		}
		if got := len(p.Locations()); got != 6 {
			t.Errorf("At(t1) has %d locations, want 6", got)
		}
		if got, ok := g.At(t2).LocationOf("sw1"); !ok || got.ID != "rack-b" {
			t.Errorf("At(t2).LocationOf(sw1) = %+v, %v, want rack-b", got, ok)
		}
	})
}

func mustAddLocation(t *testing.T, g *Graph, loc Location) {
	t.Helper()
	if err := g.AddLocation(loc); err != nil {
		t.Fatal(err)
	}
}

func mustPlace(t *testing.T, g *Graph, id, loc ID) {
	t.Helper()
	if err := g.Place(id, loc, "user:test"); err != nil {
		t.Fatal(err)
	}
}
