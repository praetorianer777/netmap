package graph

import (
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestImpactTransitive(t *testing.T) {
	req.Verifies(t, "NETMAP-R12")

	g := New()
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
		{"dc1", []ID{"vtep1"}},
		{"vxlan", nil},
		{"backup", nil},
	} {
		if got := g.Impact(tc.id); !slices.Equal(got, tc.want) {
			t.Errorf("Impact(%s) = %v, want %v", tc.id, got, tc.want)
		}
	}
}
