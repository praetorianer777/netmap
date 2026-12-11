package graph

import (
	"errors"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestRidesOverStored(t *testing.T) {
	req.Verifies(t, "NETMAP-R10")

	g := New(anyTypes{})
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
	if err := g.AddRidesOver(upper, lower, "user:test"); err != nil {
		t.Fatal(err)
	}
}

func TestRidesOverCycleRejected(t *testing.T) {
	req.Verifies(t, "NETMAP-R11")

	setup := func(t *testing.T) *Graph {
		t.Helper()
		g := New(anyTypes{})
		for _, n := range []Node{
			{ID: "fiber", Layer: Optical},
			{ID: "lambda", Layer: Optical},
			{ID: "eth", Layer: Physical},
			{ID: "vlan", Layer: L2},
		} {
			mustAddNode(t, g, n)
		}
		mustRide(t, g, "lambda", "fiber")
		mustRide(t, g, "eth", "lambda")
		mustRide(t, g, "vlan", "eth")
		return g
	}

	for _, tc := range []struct {
		name         string
		upper, lower ID
	}{
		{"self", "eth", "eth"},
		{"direct", "eth", "vlan"},
		{"through other elements", "fiber", "vlan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := setup(t)
			err := g.AddRidesOver(tc.upper, tc.lower, "user:test")
			if !errors.Is(err, ErrCycle) {
				t.Fatalf("AddRidesOver(%s, %s) = %v, want ErrCycle", tc.upper, tc.lower, err)
			}
			if got := g.RidesOver(tc.upper); slices.Contains(got, tc.lower) {
				t.Errorf("rejected relation was stored: RidesOver(%s) = %v", tc.upper, got)
			}
			if got := g.Carries(tc.lower); slices.Contains(got, tc.upper) {
				t.Errorf("rejected relation was stored: Carries(%s) = %v", tc.lower, got)
			}
		})
	}

	t.Run("layers nest in any order without a cycle", func(t *testing.T) {
		g := setup(t)
		mustAddNode(t, g, Node{ID: "vxlan", Layer: Overlay})
		mustAddNode(t, g, Node{ID: "l2-over-vxlan", Layer: L2})
		mustRide(t, g, "vxlan", "vlan")
		mustRide(t, g, "l2-over-vxlan", "vxlan")
		mustRide(t, g, "l2-over-vxlan", "fiber")
	})
}

func TestRidesOverEndsMustExist(t *testing.T) {
	req.Verifies(t, "NETMAP-R43")

	setup := func(t *testing.T) *Graph {
		t.Helper()
		g := New(anyTypes{})
		mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
		mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
		if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
			t.Fatal(err)
		}
		return g
	}

	for _, tc := range []struct {
		name         string
		upper, lower ID
	}{
		{"missing upper", "ghost", "cable1"},
		{"missing lower", "sw1", "ghost"},
		{"both missing", "ghost1", "ghost2"},
		{"empty upper", "", "cable1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := setup(t)
			err := g.AddRidesOver(tc.upper, tc.lower, "user:test")
			if !errors.Is(err, ErrUnknownElement) {
				t.Fatalf("got %v, want ErrUnknownElement", err)
			}
			if len(g.RidesOver(tc.upper)) != 0 || len(g.Carries(tc.lower)) != 0 {
				t.Error("rejected relation was stored")
			}
		})
	}

	t.Run("node over link and link over node are accepted", func(t *testing.T) {
		g := setup(t)
		mustAddNode(t, g, Node{ID: "vtep1", Layer: Overlay})
		mustRide(t, g, "vtep1", "cable1")
		mustRide(t, g, "cable1", "sw1")
	})
}
