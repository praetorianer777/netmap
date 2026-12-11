package merge_test

import (
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestEqualAddressesInDifferentNetworksStayApart(t *testing.T) {
	req.Verifies(t, "NETMAP-R83")
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	l3 := func(typ, network, vrf, key, value string) importer.Fragment {
		return importer.Fragment{Nodes: []importer.NodeEntry{{
			Node: graph.Node{ID: "x", Type: typ, Layer: graph.L3},
			Attrs: []graph.AttrValue{
				intended("network", network), intended("vrf", vrf), intended(key, value),
			},
		}}}
	}

	for _, tc := range []struct {
		typ, key, value string
	}{
		{"ip-address", "address", "10.0.0.1"},
		{"ip-subnet", "prefix", "10.0.0.0/24"},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			g := graph.New(reg)
			first := merged(t, g, reg, l3(tc.typ, "default", "default", tc.key, tc.value))
			home := first.IDs["x"]

			for _, other := range []struct{ name, network, vrf string }{
				{"other vrf", "default", "customer-a"},
				{"other network", "site-b", "default"},
				{"other network and vrf", "site-b", "customer-a"},
			} {
				p := merged(t, g, reg, l3(tc.typ, other.network, other.vrf, tc.key, tc.value))
				if len(p.Nodes) != 1 || !p.Nodes[0].New {
					t.Errorf("%s: plan nodes %+v; want one new node", other.name, p.Nodes)
				}
			}
			if n := len(g.Nodes()); n != 4 {
				t.Errorf("graph has nodes %v; want four apart", nodeIDs(g))
			}

			p := merged(t, g, reg, l3(tc.typ, "default", "default", tc.key, tc.value))
			if len(p.Nodes) != 1 || p.Nodes[0].New || p.Nodes[0].Node.ID != home {
				t.Errorf("same network and vrf: plan nodes %+v; want a match of %q", p.Nodes, home)
			}
		})
	}
}
