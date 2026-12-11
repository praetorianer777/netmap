package graph

import (
	"errors"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

// layeredTypes defines the listed node and link types, each on its layer,
// and accepts every attribute.
type layeredTypes struct {
	anyTypes
	nodes, links map[string]Layer
}

func (l layeredTypes) HasNodeType(name string) bool { _, ok := l.nodes[name]; return ok }
func (l layeredTypes) HasLinkType(name string) bool { _, ok := l.links[name]; return ok }
func (l layeredTypes) TypeLayer(name string) (Layer, bool) {
	if layer, ok := l.nodes[name]; ok {
		return layer, true
	}
	layer, ok := l.links[name]
	return layer, ok
}

func TestElementLayerMatchesTypeLayer(t *testing.T) {
	req.Verifies(t, "NETMAP-R75")

	defined := layeredTypes{
		nodes: map[string]Layer{"switch": Physical, "vpc": Cloud},
		links: map[string]Layer{"cable": Physical, "peering": Cloud},
	}
	setup := func(t *testing.T) *Graph {
		t.Helper()
		g := New(defined)
		mustAddNode(t, g, Node{ID: "s1", Type: "switch", Layer: Physical})
		mustAddNode(t, g, Node{ID: "s2", Type: "switch", Layer: Physical})
		mustAddNode(t, g, Node{ID: "v1", Type: "vpc", Layer: Cloud})
		mustAddNode(t, g, Node{ID: "v2", Type: "vpc", Layer: Cloud})
		return g
	}

	for _, tc := range []struct {
		name string
		add  func(*Graph) error
	}{
		{"switch on the cloud layer", func(g *Graph) error {
			return g.AddNode(Node{ID: "x", Type: "switch", Layer: Cloud})
		}},
		{"cloud node on the physical layer", func(g *Graph) error {
			return g.AddNode(Node{ID: "x", Type: "vpc", Layer: Physical})
		}},
		{"cable on the l2 layer", func(g *Graph) error {
			return g.AddLink(Link{ID: "x", Type: "cable", Layer: L2, A: "s1", B: "s2"})
		}},
		{"peering on the physical layer", func(g *Graph) error {
			return g.AddLink(Link{ID: "x", Type: "peering", Layer: Physical, A: "v1", B: "v2"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := setup(t)
			history := len(g.history)
			if err := tc.add(g); !errors.Is(err, ErrLayerMismatch) {
				t.Fatalf("got %v, want ErrLayerMismatch", err)
			}
			if _, ok := g.Node("x"); ok {
				t.Error("rejected element stored as a node")
			}
			if _, ok := g.Link("x"); ok {
				t.Error("rejected element stored as a link")
			}
			if got := len(g.history); got != history {
				t.Errorf("history: got %d changes, want %d", got, history)
			}
		})
	}

	t.Run("elements on their type's layer are accepted", func(t *testing.T) {
		g := setup(t)
		mustAddLink(t, g, Link{ID: "c1", Type: "cable", Layer: Physical, A: "s1", B: "s2"})
		mustAddLink(t, g, Link{ID: "p1", Type: "peering", Layer: Cloud, A: "v1", B: "v2"})
	})
}
