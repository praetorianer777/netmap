package graph

import (
	"errors"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestUniqueIDs(t *testing.T) {
	req.Verifies(t, "NETMAP-R42")

	setup := func(t *testing.T) *Graph {
		t.Helper()
		g := New(anyTypes{})
		mustAddNode(t, g, Node{ID: "sw1", Type: "switch", Layer: Physical})
		mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
		if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
			t.Fatal(err)
		}
		return g
	}

	for _, tc := range []struct {
		name string
		add  func(*Graph) error
		want error
	}{
		{"node with empty id", func(g *Graph) error { return g.AddNode(Node{Layer: L2}) }, ErrEmptyID},
		{"link with empty id", func(g *Graph) error { return g.AddLink(Link{Layer: L2, A: "sw1", B: "sw2"}) }, ErrEmptyID},
		{"node reusing a node id", func(g *Graph) error { return g.AddNode(Node{ID: "sw1", Type: "router", Layer: L3}) }, ErrDuplicateID},
		{"node reusing a link id", func(g *Graph) error { return g.AddNode(Node{ID: "cable1", Layer: Physical}) }, ErrDuplicateID},
		{"link reusing a link id", func(g *Graph) error { return g.AddLink(Link{ID: "cable1", Layer: L2, A: "sw2", B: "sw1"}) }, ErrDuplicateID},
		{"link reusing a node id", func(g *Graph) error { return g.AddLink(Link{ID: "sw2", Layer: Physical, A: "sw1", B: "sw2"}) }, ErrDuplicateID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := setup(t)
			if err := tc.add(g); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if n, _ := g.Node("sw1"); n.Type != "switch" || n.Layer != Physical {
				t.Errorf("sw1 changed to %+v", n)
			}
			if l, _ := g.Link("cable1"); l.Layer != Physical || l.A != "sw1" {
				t.Errorf("cable1 changed to %+v", l)
			}
			if len(g.Nodes()) != 2 || len(g.Links()) != 1 {
				t.Errorf("graph has %d nodes and %d links, want 2 and 1", len(g.Nodes()), len(g.Links()))
			}
		})
	}
}
