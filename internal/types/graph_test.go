package types

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
)

func TestRegistryRestrictsGraph(t *testing.T) {
	r, err := Load(fstest.MapFS{"x.yaml": {Data: []byte("types:" + nodeRouter + linkUplink)}})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(r)
	for _, n := range []graph.Node{
		{ID: "r1", Type: "router", Layer: graph.L3},
		{ID: "r2", Type: "router", Layer: graph.L3},
	} {
		if err := g.AddNode(n); err != nil {
			t.Fatalf("node %q: %v", n.ID, err)
		}
	}
	if err := g.AddLink(graph.Link{ID: "u1", Type: "uplink", Layer: graph.L3, A: "r1", B: "r2"}); err != nil {
		t.Fatalf("link of a defined type: %v", err)
	}
	if err := g.AddNode(graph.Node{ID: "f1", Type: "firewall", Layer: graph.L3}); !errors.Is(err, graph.ErrUndefinedType) {
		t.Errorf("node of an undefined type: got %v, want ErrUndefinedType", err)
	}
	if err := g.AddNode(graph.Node{ID: "u2", Type: "uplink", Layer: graph.L3}); !errors.Is(err, graph.ErrUndefinedType) {
		t.Errorf("node with a link type's name: got %v, want ErrUndefinedType", err)
	}
	if err := g.AddLink(graph.Link{ID: "u3", Type: "router", Layer: graph.L3, A: "r1", B: "r2"}); !errors.Is(err, graph.ErrUndefinedType) {
		t.Errorf("link with a node type's name: got %v, want ErrUndefinedType", err)
	}
}
