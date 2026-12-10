package graph

import (
	"errors"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestLinkEndsMustExist(t *testing.T) {
	req.Verifies(t, "NETMAP-R41")

	for _, tc := range []struct {
		name string
		a, b ID
	}{
		{"missing A", "ghost", "sw1"},
		{"missing B", "sw1", "ghost"},
		{"both missing", "ghost1", "ghost2"},
		{"empty end", "sw1", ""},
		{"end is a link, not a node", "sw1", "cable1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := New(anyTypes{})
			mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
			mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
			if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
				t.Fatal(err)
			}
			err := g.AddLink(Link{ID: "l2", Layer: Physical, A: tc.a, B: tc.b})
			if !errors.Is(err, ErrUnknownNode) {
				t.Fatalf("got %v, want ErrUnknownNode", err)
			}
			if _, ok := g.Link("l2"); ok || len(g.Links()) != 1 {
				t.Error("rejected link was stored")
			}
		})
	}

	t.Run("link between existing nodes is accepted", func(t *testing.T) {
		g := New(anyTypes{})
		mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
		mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
		if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
			t.Fatal(err)
		}
	})
}
