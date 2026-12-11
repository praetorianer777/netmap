package graph

import (
	"reflect"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestGraphAtFutureTimeIsCurrentGraph(t *testing.T) {
	req.Verifies(t, "NETMAP-R66")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t2.Add(time.Hour)
	clock := t1
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }

	mustAddLocation(t, g, Location{ID: "eu", Level: Region})
	mustAddLocation(t, g, Location{ID: "fra1", Name: "Frankfurt 1", Level: Site, Parent: "eu"})
	if err := g.AddNode(Node{ID: "sw1", Layer: Physical}, AttrValue{"hostname", Observed, "sw1", "collector:snmp"}); err != nil {
		t.Fatal(err)
	}
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw3", Layer: Physical})
	mustPlace(t, g, "sw1", "fra1")

	clock = t2
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}, AttrValue{"length-m", Intended, "5", "user:alice"}); err != nil {
		t.Fatal(err)
	}
	mustAddLink(t, g, Link{ID: "tunnel", Layer: Overlay, A: "sw1", B: "sw2"})
	mustRide(t, g, "tunnel", "cable1")
	mustSetAttr(t, g, "sw1", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw1", Observed, "mtu", "1500", "collector:snmp")

	clock = t3
	mustSetAttr(t, g, "sw1", Observed, "mtu", "9216", "collector:snmp")
	if err := g.SetType("sw2", "switch", "user:bob"); err != nil {
		t.Fatal(err)
	}
	if err := g.RemoveAttr("cable1", "length-m", Intended, "user:bob"); err != nil {
		t.Fatal(err)
	}
	if err := g.RemoveNode("sw3", "user:bob"); err != nil {
		t.Fatal(err)
	}

	clock = t3.Add(48 * time.Hour)
	for _, at := range []time.Time{t3.Add(time.Nanosecond), t3.Add(time.Hour), t3.Add(365 * 24 * time.Hour)} {
		t.Run(at.Format(time.RFC3339Nano), func(t *testing.T) {
			future := g.At(at)
			for _, f := range []struct {
				name      string
				got, want any
			}{
				{"nodes", future.nodes, g.nodes},
				{"links", future.links, g.links},
				{"rides over", future.over, g.over},
				{"carried by", future.under, g.under},
				{"rides-over sources", future.rideSource, g.rideSource},
				{"values", future.attrs, g.attrs},
				{"locations", future.locations, g.locations},
				{"placements", future.placed, g.placed},
				{"placement sources", future.placeSource, g.placeSource},
				{"nodes inside locations", future.inside, g.inside},
				{"history", future.history, g.history},
			} {
				if !reflect.DeepEqual(f.got, f.want) {
					t.Errorf("%s:\n got %+v\nwant %+v", f.name, f.got, f.want)
				}
			}
			for _, id := range []ID{"sw1", "sw2", "sw3", "cable1", "tunnel"} {
				if got, want := future.Attrs(id), g.Attrs(id); !reflect.DeepEqual(got, want) {
					t.Errorf("Attrs(%s):\n got %+v\nwant %+v", id, got, want)
				}
			}
			if got, want := future.Misfits(), g.Misfits(); !reflect.DeepEqual(got, want) {
				t.Errorf("Misfits:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}
