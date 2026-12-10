package graph

import (
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestImpactTransitive(t *testing.T) {
	req.Verifies(t, "NETMAP-R12")

	g := New(anyTypes{})
	for _, n := range []Node{
		{ID: "dc1", Layer: Physical},
		{ID: "dc2", Layer: Physical},
		{ID: "vtep1", Layer: Overlay},
	} {
		mustAddNode(t, g, n)
	}
	for _, l := range []Link{
		{ID: "fiber", Layer: Optical, A: "dc1", B: "dc2"},
		{ID: "lambda", Layer: Optical, A: "dc1", B: "dc2"},
		{ID: "dci", Layer: Physical, A: "dc1", B: "dc2"},
		{ID: "ebgp", Layer: L3, A: "dc1", B: "dc2"},
		{ID: "vxlan", Layer: Overlay, A: "dc1", B: "dc2"},
		{ID: "backup", Layer: Physical, A: "dc1", B: "dc2"},
	} {
		if err := g.AddLink(l); err != nil {
			t.Fatal(err)
		}
	}
	mustRide(t, g, "lambda", "fiber")
	mustRide(t, g, "dci", "lambda")
	mustRide(t, g, "ebgp", "dci")
	mustRide(t, g, "vxlan", "ebgp")
	mustRide(t, g, "vxlan", "dci")
	mustRide(t, g, "vtep1", "dc1")

	for _, tc := range []struct {
		id   ID
		want []ID
	}{
		{"fiber", []ID{"dci", "ebgp", "lambda", "vxlan"}},
		{"ebgp", []ID{"vxlan"}},
		{"dc1", []ID{"backup", "dci", "ebgp", "fiber", "lambda", "vtep1", "vxlan"}},
		{"vxlan", nil},
		{"backup", nil},
	} {
		if got := g.Impact(tc.id); !slices.Equal(got, tc.want) {
			t.Errorf("Impact(%s) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestImpactOfNodeIncludesLinks(t *testing.T) {
	req.Verifies(t, "NETMAP-R44")

	g := New(anyTypes{})
	for _, n := range []Node{
		{ID: "leaf1", Layer: Physical},
		{ID: "leaf2", Layer: Physical},
		{ID: "spine1", Layer: Physical},
		{ID: "spine2", Layer: Physical},
	} {
		mustAddNode(t, g, n)
	}
	for _, l := range []Link{
		{ID: "leaf1-spine1", Layer: Physical, A: "leaf1", B: "spine1"},
		{ID: "spine1-leaf2", Layer: Physical, A: "spine1", B: "leaf2"},
		{ID: "leaf1-spine2", Layer: Physical, A: "leaf1", B: "spine2"},
		{ID: "spine2-leaf2", Layer: Physical, A: "spine2", B: "leaf2"},
		{ID: "bgp-1", Layer: L3, A: "leaf1", B: "leaf2"},
		{ID: "bgp-2", Layer: L3, A: "leaf1", B: "leaf2"},
		{ID: "vxlan", Layer: Overlay, A: "leaf1", B: "leaf2"},
	} {
		if err := g.AddLink(l); err != nil {
			t.Fatal(err)
		}
	}
	mustRide(t, g, "bgp-1", "leaf1-spine1")
	mustRide(t, g, "bgp-1", "spine1-leaf2")
	mustRide(t, g, "bgp-2", "leaf1-spine2")
	mustRide(t, g, "bgp-2", "spine2-leaf2")
	mustRide(t, g, "vxlan", "bgp-1")

	for _, tc := range []struct {
		id   ID
		want []ID
	}{
		{"spine1", []ID{"bgp-1", "leaf1-spine1", "spine1-leaf2", "vxlan"}},
		{"spine2", []ID{"bgp-2", "leaf1-spine2", "spine2-leaf2"}},
		{"leaf1-spine1", []ID{"bgp-1", "vxlan"}},
	} {
		if got := g.Impact(tc.id); !slices.Equal(got, tc.want) {
			t.Errorf("Impact(%s) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestImpactFollowsAffectedNodes(t *testing.T) {
	req.Verifies(t, "NETMAP-R45")

	g := New(anyTypes{})
	for _, n := range []Node{
		{ID: "leaf1", Layer: Physical},
		{ID: "leaf2", Layer: Physical},
		{ID: "vtep1", Layer: Overlay},
		{ID: "vtep2", Layer: Overlay},
		{ID: "vrf-red", Layer: Overlay},
	} {
		mustAddNode(t, g, n)
	}
	for _, l := range []Link{
		{ID: "uplink", Layer: Physical, A: "leaf1", B: "leaf2"},
		{ID: "vxlan-100", Layer: Overlay, A: "vtep1", B: "vtep2"},
		{ID: "evpn-type5", Layer: Overlay, A: "vrf-red", B: "vtep2"},
	} {
		if err := g.AddLink(l); err != nil {
			t.Fatal(err)
		}
	}
	mustRide(t, g, "vtep1", "leaf1")
	mustRide(t, g, "vtep2", "leaf2")
	mustRide(t, g, "vrf-red", "vxlan-100")

	for _, tc := range []struct {
		id   ID
		want []ID
	}{
		{"leaf1", []ID{"evpn-type5", "uplink", "vrf-red", "vtep1", "vxlan-100"}},
		{"vtep1", []ID{"evpn-type5", "vrf-red", "vxlan-100"}},
		{"uplink", nil},
	} {
		if got := g.Impact(tc.id); !slices.Equal(got, tc.want) {
			t.Errorf("Impact(%s) = %v, want %v", tc.id, got, tc.want)
		}
	}
}
