package graph

import (
	"errors"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestLayerRequired(t *testing.T) {
	req.Verifies(t, "NETMAP-R9")

	t.Run("every known layer is accepted", func(t *testing.T) {
		g := New(anyTypes{})
		for _, l := range Layers() {
			if err := g.AddNode(Node{ID: ID("n-" + string(l)), Layer: l}); err != nil {
				t.Fatalf("node on layer %q: %v", l, err)
			}
		}
		for _, l := range Layers() {
			lk := Link{ID: ID("l-" + string(l)), Layer: l, A: "n-physical", B: "n-l2"}
			if err := g.AddLink(lk); err != nil {
				t.Fatalf("link on layer %q: %v", l, err)
			}
		}
		if got, want := len(g.Nodes()), len(Layers()); got != want {
			t.Fatalf("nodes: got %d, want %d", got, want)
		}
		if got, want := len(g.Links()), len(Layers()); got != want {
			t.Fatalf("links: got %d, want %d", got, want)
		}
	})

	for _, tc := range []struct {
		name  string
		layer Layer
	}{
		{"missing layer", ""},
		{"unknown layer", "l7"},
		{"wrong case", "Physical"},
	} {
		t.Run("node with "+tc.name+" is rejected", func(t *testing.T) {
			g := New(anyTypes{})
			err := g.AddNode(Node{ID: "n1", Layer: tc.layer})
			if !errors.Is(err, ErrInvalidLayer) {
				t.Fatalf("got %v, want ErrInvalidLayer", err)
			}
			if _, ok := g.Node("n1"); ok || len(g.Nodes()) != 0 {
				t.Fatal("rejected node was stored")
			}
		})
		t.Run("link with "+tc.name+" is rejected", func(t *testing.T) {
			g := New(anyTypes{})
			mustAddNode(t, g, Node{ID: "a", Layer: Physical})
			mustAddNode(t, g, Node{ID: "b", Layer: Physical})
			err := g.AddLink(Link{ID: "l1", Layer: tc.layer, A: "a", B: "b"})
			if !errors.Is(err, ErrInvalidLayer) {
				t.Fatalf("got %v, want ErrInvalidLayer", err)
			}
			if _, ok := g.Link("l1"); ok || len(g.Links()) != 0 {
				t.Fatal("rejected link was stored")
			}
		})
	}
}

func TestParseLayer(t *testing.T) {
	for _, l := range Layers() {
		got, err := ParseLayer(string(l))
		if err != nil || got != l {
			t.Fatalf("ParseLayer(%q) = %q, %v", l, got, err)
		}
	}
	if _, err := ParseLayer("mpls"); !errors.Is(err, ErrInvalidLayer) {
		t.Fatalf("ParseLayer(mpls): got %v, want ErrInvalidLayer", err)
	}
}

func mustAddNode(t *testing.T, g *Graph, n Node) {
	t.Helper()
	if err := g.AddNode(n); err != nil {
		t.Fatal(err)
	}
}
