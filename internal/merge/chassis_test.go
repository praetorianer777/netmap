package merge_test

import (
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestSameHostnameDifferentChassisStayApart(t *testing.T) {
	req.Verifies(t, "NETMAP-R94")
	req.Verifies(t, "NETMAP-R129")

	reg, err := types.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	one := func(t *testing.T, g *graph.Graph, frag importer.Fragment) merge.NodeChange {
		t.Helper()
		p := merged(t, g, reg, frag)
		if len(p.Nodes) != 1 {
			t.Fatalf("plan nodes %+v; want one", p.Nodes)
		}
		return p.Nodes[0]
	}
	device := func(typ string, attrs ...graph.AttrValue) importer.Fragment {
		return importer.Fragment{Nodes: []importer.NodeEntry{node("x", typ, attrs...)}}
	}

	for _, typ := range []string{"router", "switch", "firewall", "server"} {
		t.Run(typ, func(t *testing.T) {
			g := graph.New(reg)
			first := one(t, g, device(typ, observed("hostname", "core1"), observed("chassis-id", "02:00:00:00:00:01")))
			second := one(t, g, device(typ, observed("hostname", "core1"), observed("chassis-id", "02:00:00:00:00:02")))
			if !second.New || second.Node.ID == first.Node.ID {
				t.Fatalf("second chassis with hostname core1 = %+v; want a new device beside %s", second, first.Node.ID)
			}
			for _, c := range []struct {
				chassis, mgmt string
				want          graph.ID
			}{{"02:00:00:00:00:01", "192.0.2.1", first.Node.ID}, {"02:00:00:00:00:02", "192.0.2.2", second.Node.ID}} {
				got := one(t, g, device(typ, observed("hostname", "core1"), observed("chassis-id", c.chassis), observed("management-address", c.mgmt)))
				if got.New || got.Node.ID != c.want {
					t.Errorf("re-import of chassis %s = %+v; want it merged into %s", c.chassis, got, c.want)
				}
			}

			sameChassis := one(t, g, device(typ, observed("hostname", "core2"), observed("chassis-id", "02:00:00:00:00:01")))
			if !sameChassis.New {
				t.Errorf("hostname core2 with the chassis ID of core1 merged into %s; want a new device", sameChassis.Node.ID)
			}
			if n := len(g.Nodes()); n != 3 {
				t.Errorf("graph has %v; want three devices", nodeIDs(g))
			}
		})
	}

	t.Run("one import with two chassis of one hostname", func(t *testing.T) {
		g := graph.New(reg)
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("a", "switch", observed("hostname", "leaf"), observed("chassis-id", "A")),
			node("b", "switch", observed("hostname", "leaf"), observed("chassis-id", "B")),
		}})
		if len(p.Nodes) != 2 || !p.Nodes[0].New || !p.Nodes[1].New {
			t.Errorf("plan nodes %+v; want two new switches", p.Nodes)
		}
	})

	t.Run("a device without chassis ID still matches by hostname", func(t *testing.T) {
		g := graph.New(reg)
		first := one(t, g, device("router", intended("hostname", "edge1")))
		got := one(t, g, device("router", observed("hostname", "edge1"), observed("chassis-id", "C1")))
		if got.New || got.Node.ID != first.Node.ID {
			t.Errorf("import with chassis ID = %+v; want it merged into %s, which has none", got, first.Node.ID)
		}
	})
}
