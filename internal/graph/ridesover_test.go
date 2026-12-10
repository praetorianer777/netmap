package graph

import (
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestRidesOverStored(t *testing.T) {
	req.Verifies(t, "NETMAP-R10")

	g := New()
	for _, n := range []Node{
		{ID: "leaf1", Layer: Physical},
		{ID: "leaf2", Layer: Physical},
		{ID: "spine1", Layer: Physical},
		{ID: "vtep1", Layer: Overlay},
	} {
		mustAddNode(t, g, n)
	}
	for _, l := range []Link{
		{ID: "leaf1-spine1", Layer: Physical, A: "leaf1", B: "spine1"},
		{ID: "spine1-leaf2", Layer: Physical, A: "spine1", B: "leaf2"},
		{ID: "vxlan-100", Layer: Overlay, A: "leaf1", B: "leaf2"},
	} {
		if err := g.AddLink(l); err != nil {
			t.Fatal(err)
		}
	}

	mustRide(t, g, "vxlan-100", "leaf1-spine1")
	mustRide(t, g, "vxlan-100", "spine1-leaf2")
	mustRide(t, g, "vtep1", "leaf1")
	mustRide(t, g, "vxlan-100", "leaf1-spine1")

	if got, want := g.RidesOver("vxlan-100"), []ID{"leaf1-spine1", "spine1-leaf2"}; !slices.Equal(got, want) {
		t.Errorf("RidesOver(vxlan-100) = %v, want %v", got, want)
	}
	if got, want := g.Carries("leaf1-spine1"), []ID{"vxlan-100"}; !slices.Equal(got, want) {
		t.Errorf("Carries(leaf1-spine1) = %v, want %v", got, want)
	}
	if got, want := g.RidesOver("vtep1"), []ID{"leaf1"}; !slices.Equal(got, want) {
		t.Errorf("RidesOver(vtep1) = %v, want %v", got, want)
	}
	if got, want := g.Carries("leaf1"), []ID{"vtep1"}; !slices.Equal(got, want) {
		t.Errorf("Carries(leaf1) = %v, want %v", got, want)
	}
	if got := g.RidesOver("leaf1-spine1"); len(got) != 0 {
		t.Errorf("RidesOver(leaf1-spine1) = %v, want none", got)
	}
}

func mustRide(t *testing.T, g *Graph, upper, lower ID) {
	t.Helper()
	if err := g.AddRidesOver(upper, lower); err != nil {
		t.Fatal(err)
	}
}
