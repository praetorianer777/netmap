package graph

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

// anyTypes accepts every type name, so tests about other rules need no
// type definitions.
type anyTypes struct{}

func (anyTypes) HasNodeType(string) bool        { return true }
func (anyTypes) HasLinkType(string) bool        { return true }
func (anyTypes) TypeLayer(string) (Layer, bool) { return "", false }
func (anyTypes) AttrCheck(string, string) (func(string) error, bool) {
	return func(string) error { return nil }, true
}
func (anyTypes) AttrEqual(string, string) (func(a, b string) bool, bool) {
	return func(a, b string) bool { return a == b }, true
}
func (anyTypes) Required(string) []string { return nil }

// fixedTypes defines only the listed types and accepts every attribute.
type fixedTypes struct {
	anyTypes
	nodes, links []string
}

func (f fixedTypes) HasNodeType(name string) bool { return slices.Contains(f.nodes, name) }
func (f fixedTypes) HasLinkType(name string) bool { return slices.Contains(f.links, name) }

func TestUndefinedTypeRejected(t *testing.T) {
	req.Verifies(t, "NETMAP-R46")

	defined := fixedTypes{nodes: []string{"router", "switch"}, links: []string{"cable"}}
	setup := func(t *testing.T) *Graph {
		t.Helper()
		g := New(defined)
		mustAddNode(t, g, Node{ID: "r1", Type: "router", Layer: Physical})
		mustAddNode(t, g, Node{ID: "s1", Type: "switch", Layer: Physical})
		mustAddLink(t, g, Link{ID: "c1", Type: "cable", Layer: Physical, A: "r1", B: "s1"})
		return g
	}

	for _, tc := range []struct {
		name string
		add  func(*Graph) error
	}{
		{"node of an undefined type", func(g *Graph) error {
			return g.AddNode(Node{ID: "x", Type: "firewall", Layer: Physical})
		}},
		{"node without a type", func(g *Graph) error {
			return g.AddNode(Node{ID: "x", Layer: Physical})
		}},
		{"node with a link type's name", func(g *Graph) error {
			return g.AddNode(Node{ID: "x", Type: "cable", Layer: Physical})
		}},
		{"node type name in another case", func(g *Graph) error {
			return g.AddNode(Node{ID: "x", Type: "Router", Layer: Physical})
		}},
		{"link of an undefined type", func(g *Graph) error {
			return g.AddLink(Link{ID: "x", Type: "fibre", Layer: Physical, A: "r1", B: "s1"})
		}},
		{"link without a type", func(g *Graph) error {
			return g.AddLink(Link{ID: "x", Layer: Physical, A: "r1", B: "s1"})
		}},
		{"link with a node type's name", func(g *Graph) error {
			return g.AddLink(Link{ID: "x", Type: "router", Layer: Physical, A: "r1", B: "s1"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := setup(t)
			history := len(g.history)
			if err := tc.add(g); !errors.Is(err, ErrUndefinedType) {
				t.Fatalf("got %v, want ErrUndefinedType", err)
			}
			if _, ok := g.Node("x"); ok {
				t.Error("rejected element stored as a node")
			}
			if _, ok := g.Link("x"); ok {
				t.Error("rejected element stored as a link")
			}
			if got, want := len(g.Nodes()), 2; got != want {
				t.Errorf("nodes: got %d, want %d", got, want)
			}
			if got, want := len(g.Links()), 1; got != want {
				t.Errorf("links: got %d, want %d", got, want)
			}
			if got := len(g.history); got != history {
				t.Errorf("history: got %d changes, want %d", got, history)
			}
			mustAddNode(t, g, Node{ID: "x", Type: "switch", Layer: Physical})
		})
	}

	t.Run("defined types are accepted", func(t *testing.T) {
		g := setup(t)
		if n, ok := g.Node("r1"); !ok || n.Type != "router" {
			t.Fatalf("node r1: got %+v, %v", n, ok)
		}
		if l, ok := g.Link("c1"); !ok || l.Type != "cable" {
			t.Fatalf("link c1: got %+v, %v", l, ok)
		}
	})

	t.Run("past graph keeps the check", func(t *testing.T) {
		t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		clock := t1
		g := New(defined)
		g.now = func() time.Time { return clock }
		mustAddNode(t, g, Node{ID: "r1", Type: "router", Layer: Physical})
		clock = t1.Add(time.Hour)
		mustAddNode(t, g, Node{ID: "s1", Type: "switch", Layer: Physical})

		past := g.At(t1)
		if err := past.AddNode(Node{ID: "x", Type: "firewall", Layer: Physical}); !errors.Is(err, ErrUndefinedType) {
			t.Fatalf("undefined node type in past graph: got %v, want ErrUndefinedType", err)
		}
		if err := past.AddLink(Link{ID: "y", Type: "router", Layer: Physical, A: "r1", B: "r1"}); !errors.Is(err, ErrUndefinedType) {
			t.Fatalf("node type as link type in past graph: got %v, want ErrUndefinedType", err)
		}
		mustAddNode(t, past, Node{ID: "s2", Type: "switch", Layer: Physical})
		mustAddLink(t, past, Link{ID: "c1", Type: "cable", Layer: Physical, A: "r1", B: "s2"})
	})

	t.Run("nil types panics", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("New(nil) did not panic")
			}
		}()
		New(nil)
	})
}
