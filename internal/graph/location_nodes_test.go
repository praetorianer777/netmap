package graph

import (
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestNodesInLocationIncludeNestedLocations(t *testing.T) {
	req.Verifies(t, "NETMAP-R69")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clock := t1
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }
	for _, loc := range []Location{
		{ID: "eu", Level: Region},
		{ID: "fra1", Level: Site, Parent: "eu"},
		{ID: "fra2", Level: Site, Parent: "eu"},
		{ID: "fra1-b1", Level: Building, Parent: "fra1"},
		{ID: "fra1-b1-r1", Level: Room, Parent: "fra1-b1"},
		{ID: "rack-a", Level: Rack, Parent: "fra1-b1-r1"},
		{ID: "rack-b", Level: Rack, Parent: "fra1-b1-r1"},
		{ID: "fra2-b1", Level: Building, Parent: "fra2"},
	} {
		mustAddLocation(t, g, loc)
	}
	for _, id := range []ID{"core", "sw1", "sw2", "sw3", "fw1", "loose"} {
		mustAddNode(t, g, Node{ID: id, Layer: Physical})
	}
	mustPlace(t, g, "core", "fra1")
	mustPlace(t, g, "sw1", "rack-a")
	mustPlace(t, g, "sw2", "rack-b")
	mustPlace(t, g, "sw3", "fra1-b1-r1")
	mustPlace(t, g, "fw1", "fra2-b1")

	for loc, want := range map[ID][]ID{
		"eu":         {"core", "fw1", "sw1", "sw2", "sw3"},
		"fra1":       {"core", "sw1", "sw2", "sw3"},
		"fra1-b1":    {"sw1", "sw2", "sw3"},
		"fra1-b1-r1": {"sw1", "sw2", "sw3"},
		"rack-a":     {"sw1"},
		"fra2":       {"fw1"},
		"fra2-b1":    {"fw1"},
		"nowhere":    nil,
	} {
		if got := g.NodesIn(loc); !slices.Equal(got, want) {
			t.Errorf("NodesIn(%s) = %v, want %v", loc, got, want)
		}
	}

	clock = t1.Add(time.Hour)
	mustPlace(t, g, "sw1", "fra2-b1")
	if got, want := g.NodesIn("fra1"), []ID{"core", "sw2", "sw3"}; !slices.Equal(got, want) {
		t.Errorf("after moving sw1 NodesIn(fra1) = %v, want %v", got, want)
	}
	if got, want := g.NodesIn("fra2"), []ID{"fw1", "sw1"}; !slices.Equal(got, want) {
		t.Errorf("after moving sw1 NodesIn(fra2) = %v, want %v", got, want)
	}
	if got, want := g.At(t1).NodesIn("fra1"), []ID{"core", "sw1", "sw2", "sw3"}; !slices.Equal(got, want) {
		t.Errorf("At(t1).NodesIn(fra1) = %v, want %v", got, want)
	}

	t.Run("a parent cycle in a stored history does not loop", func(t *testing.T) {
		old := New(anyTypes{})
		for _, r := range []Record{
			{Kind: RecordLocationAdded, At: t1, Location: Location{ID: "a", Level: Site, Parent: "b"}},
			{Kind: RecordLocationAdded, At: t1, Location: Location{ID: "b", Level: Building, Parent: "a"}},
			{Kind: RecordNodeAdded, At: t1, Node: Node{ID: "n", Layer: Physical}},
			{Kind: RecordNodePlaced, At: t1, ID: "n", Place: "b"},
		} {
			if err := old.Replay(r); err != nil {
				t.Fatal(err)
			}
		}
		if got, want := old.NodesIn("a"), []ID{"n"}; !slices.Equal(got, want) {
			t.Errorf("NodesIn(a) = %v, want %v", got, want)
		}
	})
}
