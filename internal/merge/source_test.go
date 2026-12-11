package merge_test

import (
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestConfirmRecordsTheImportSource(t *testing.T) {
	req.Verifies(t, "NETMAP-R105")

	g, reg := pendingGraph(t)
	p := merge.NewPending(g, reg)
	start := time.Now()
	s, err := p.Stage(pendingFragment(), sourceB)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Confirm(s.ID); err != nil {
		t.Fatal(err)
	}

	var eth0, port graph.ID
	for from, id := range map[string]*graph.ID{"f-eth0": &eth0, "f-port": &port} {
		for _, n := range s.Preview.Nodes {
			if n.From == graph.ID(from) {
				*id = n.ID
			}
		}
		for _, l := range s.Preview.Links {
			if l.From == graph.ID(from) {
				*id = l.ID
			}
		}
	}
	if n, ok := g.Node(eth0); !ok || n.Source != sourceB {
		t.Errorf("added node %q = %+v, %v; want source %q", eth0, n, ok, sourceB)
	}
	if l, ok := g.Link(port); !ok || l.Source != sourceB {
		t.Errorf("added link %q = %+v, %v; want source %q", port, l, ok, sourceB)
	}
	if src, ok := g.RidesOverSource(port, eth0); !ok || src != sourceB {
		t.Errorf("added rides-over source = %q, %v; want %q", src, ok, sourceB)
	}
	if n, _ := g.Node("r1"); n.Source != graph.UnknownSource {
		t.Errorf("matched node r1 source = %q, want it unchanged (%q)", n.Source, graph.UnknownSource)
	}
	changes := g.Changes(start, time.Now().Add(time.Second))
	if len(changes) == 0 {
		t.Fatal("confirming the import listed no changes")
	}
	for _, c := range changes {
		if c.Source != sourceB {
			t.Errorf("change %+v from the import, want source %q", c, sourceB)
		}
	}
}
