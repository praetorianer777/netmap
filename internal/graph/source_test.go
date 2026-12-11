package graph

import (
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestEveryElementRecordsItsSource(t *testing.T) {
	req.Verifies(t, "NETMAP-R105")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	clock := t1
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }
	var records []Record
	g.OnCommit(func(r Record) { records = append(records, r) })

	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical, Source: "importer:netplan"})
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical, Source: "collector:snmp"})
	mustAddLink(t, g, Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2", Source: "collector:lldp"})
	mustAddLink(t, g, Link{ID: "tunnel", Layer: Overlay, A: "sw1", B: "sw2", Source: "importer:netplan"})
	if err := g.AddRidesOver("tunnel", "cable1", "importer:netplan"); err != nil {
		t.Fatal(err)
	}
	mustAddLocation(t, g, Location{ID: "eu", Level: Region, Source: "user:alice"})
	mustAddLocation(t, g, Location{ID: "fra1", Level: Site, Parent: "eu", Source: "user:bob"})
	if err := g.Place("sw1", "eu", "user:alice"); err != nil {
		t.Fatal(err)
	}

	clock = t2
	if err := g.AddRidesOver("tunnel", "cable1", "user:carol"); err != nil {
		t.Fatal(err)
	}
	if err := g.Place("sw1", "eu", "user:carol"); err != nil {
		t.Fatal(err)
	}
	if err := g.Place("sw1", "fra1", "user:bob"); err != nil {
		t.Fatal(err)
	}
	mustAddNode(t, g, Node{ID: "sw3", Layer: Physical})

	type sources struct {
		nodes, links, locations map[ID]string
		ride, placement         string
	}
	read := func(g *Graph) sources {
		s := sources{nodes: map[ID]string{}, links: map[ID]string{}, locations: map[ID]string{}}
		for _, n := range g.Nodes() {
			s.nodes[n.ID] = n.Source
		}
		for _, l := range g.Links() {
			s.links[l.ID] = l.Source
		}
		for _, l := range g.Locations() {
			s.locations[l.ID] = l.Source
		}
		s.ride, _ = g.RidesOverSource("tunnel", "cable1")
		s.placement, _ = g.PlacementSource("sw1")
		return s
	}
	check := func(t *testing.T, got, want sources) {
		t.Helper()
		for _, m := range []struct {
			what      string
			got, want map[ID]string
		}{{"node", got.nodes, want.nodes}, {"link", got.links, want.links}, {"location", got.locations, want.locations}} {
			if len(m.got) != len(m.want) {
				t.Errorf("%s sources = %v, want %v", m.what, m.got, m.want)
			}
			for id, src := range m.want {
				if m.got[id] != src {
					t.Errorf("%s %s source = %q, want %q", m.what, id, m.got[id], src)
				}
			}
		}
		if got.ride != want.ride {
			t.Errorf("rides-over tunnel over cable1 source = %q, want %q", got.ride, want.ride)
		}
		if got.placement != want.placement {
			t.Errorf("placement of sw1 source = %q, want %q", got.placement, want.placement)
		}
	}
	now := sources{
		nodes:     map[ID]string{"sw1": "importer:netplan", "sw2": "collector:snmp", "sw3": UnknownSource},
		links:     map[ID]string{"cable1": "collector:lldp", "tunnel": "importer:netplan"},
		locations: map[ID]string{"eu": "user:alice", "fra1": "user:bob"},
		ride:      "importer:netplan",
		placement: "user:bob",
	}

	t.Run("the graph returns the source with each element, relation, location and placement", func(t *testing.T) {
		check(t, read(g), now)
		if n, _ := g.Node("sw1"); n.Source != "importer:netplan" {
			t.Errorf("Node(sw1).Source = %q, want importer:netplan", n.Source)
		}
		if l, _ := g.Link("cable1"); l.Source != "collector:lldp" {
			t.Errorf("Link(cable1).Source = %q, want collector:lldp", l.Source)
		}
		if loc, _ := g.Location("fra1"); loc.Source != "user:bob" {
			t.Errorf("Location(fra1).Source = %q, want user:bob", loc.Source)
		}
		if _, ok := g.RidesOverSource("cable1", "tunnel"); ok {
			t.Error("RidesOverSource reports a relation the graph does not hold")
		}
		if _, ok := g.PlacementSource("sw2"); ok {
			t.Error("PlacementSource reports a source for a node placed nowhere")
		}
	})

	t.Run("a past graph keeps the sources of its time", func(t *testing.T) {
		past := now
		past.nodes = map[ID]string{"sw1": "importer:netplan", "sw2": "collector:snmp"}
		past.placement = "user:alice"
		check(t, read(g.At(t1)), past)
	})

	t.Run("the list of changes names the source of every addition", func(t *testing.T) {
		want := []Change{
			{Kind: Added, Subject: SubjectNode, At: t1, Source: "importer:netplan", ID: "sw1"},
			{Kind: Added, Subject: SubjectNode, At: t1, Source: "collector:snmp", ID: "sw2"},
			{Kind: Added, Subject: SubjectLink, At: t1, Source: "collector:lldp", ID: "cable1"},
			{Kind: Added, Subject: SubjectLink, At: t1, Source: "importer:netplan", ID: "tunnel"},
			{Kind: Added, Subject: SubjectRidesOver, At: t1, Source: "importer:netplan", ID: "tunnel", Lower: "cable1"},
			{Kind: Added, Subject: SubjectLocation, At: t1, Source: "user:alice", ID: "eu"},
			{Kind: Added, Subject: SubjectLocation, At: t1, Source: "user:bob", ID: "fra1"},
			{Kind: Added, Subject: SubjectPlacement, At: t1, Source: "user:alice", ID: "sw1", New: "eu"},
			{Kind: Changed, Subject: SubjectPlacement, At: t2, Source: "user:bob", ID: "sw1", Old: "eu", New: "fra1"},
			{Kind: Added, Subject: SubjectNode, At: t2, Source: UnknownSource, ID: "sw3"},
		}
		if got := g.Changes(t1.Add(-time.Second), t2); !slices.Equal(got, want) {
			t.Errorf("Changes:\n got %+v\nwant %+v", got, want)
		}
	})

	t.Run("the stored records carry the sources and replay them", func(t *testing.T) {
		replayed := New(anyTypes{})
		for _, r := range records {
			if err := replayed.Replay(r); err != nil {
				t.Fatalf("Replay(%+v): %v", r, err)
			}
		}
		check(t, read(replayed), now)
		if got, want := replayed.Changes(t1.Add(-time.Second), t2), g.Changes(t1.Add(-time.Second), t2); !slices.Equal(got, want) {
			t.Errorf("replayed changes:\n got %+v\nwant %+v", got, want)
		}
	})

	t.Run("records written before sources were recorded replay with the unknown source", func(t *testing.T) {
		old := New(anyTypes{})
		for _, r := range []Record{
			{Kind: RecordNodeAdded, At: t1, Node: Node{ID: "sw1", Layer: Physical}},
			{Kind: RecordNodeAdded, At: t1, Node: Node{ID: "sw2", Layer: Physical}},
			{Kind: RecordLinkAdded, At: t1, Link: Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}},
			{Kind: RecordLinkAdded, At: t1, Link: Link{ID: "tunnel", Layer: Overlay, A: "sw1", B: "sw2"}},
			{Kind: RecordRidesOverAdded, At: t1, Upper: "tunnel", Lower: "cable1"},
			{Kind: RecordLocationAdded, At: t1, Location: Location{ID: "eu", Level: Region}},
			{Kind: RecordNodePlaced, At: t1, ID: "sw1", Place: "eu"},
		} {
			if err := old.Replay(r); err != nil {
				t.Fatalf("Replay(%+v): %v", r, err)
			}
		}
		check(t, read(old), sources{
			nodes:     map[ID]string{"sw1": UnknownSource, "sw2": UnknownSource},
			links:     map[ID]string{"cable1": UnknownSource, "tunnel": UnknownSource},
			locations: map[ID]string{"eu": UnknownSource},
			ride:      UnknownSource,
			placement: UnknownSource,
		})
		for _, c := range old.Changes(t1.Add(-time.Second), t1) {
			if c.Source != UnknownSource {
				t.Errorf("change %+v from an old record, want source %q", c, UnknownSource)
			}
		}
	})

	t.Run("a relation or placement added again after its removal records the new source", func(t *testing.T) {
		g := g.At(t2)
		if err := g.RemoveRidesOver("tunnel", "cable1", ""); err != nil {
			t.Fatal(err)
		}
		if src, ok := g.RidesOverSource("tunnel", "cable1"); ok {
			t.Errorf("removed rides-over relation still has source %q", src)
		}
		if err := g.AddRidesOver("tunnel", "cable1", "user:carol"); err != nil {
			t.Fatal(err)
		}
		if src, _ := g.RidesOverSource("tunnel", "cable1"); src != "user:carol" {
			t.Errorf("rides-over added again has source %q, want user:carol", src)
		}
		if err := g.Place("sw3", "eu", "user:alice"); err != nil {
			t.Fatal(err)
		}
		if err := g.RemoveNode("sw3", ""); err != nil {
			t.Fatal(err)
		}
		if src, ok := g.PlacementSource("sw3"); ok {
			t.Errorf("removed node still has placement source %q", src)
		}
	})
}
