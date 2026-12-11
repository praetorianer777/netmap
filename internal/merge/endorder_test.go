package merge_test

import (
	"errors"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func link(id, typ string, layer graph.Layer, a, b string, attrs ...graph.AttrValue) importer.LinkEntry {
	return importer.LinkEntry{Link: graph.Link{ID: graph.ID(id), Type: typ, Layer: layer, A: graph.ID(a), B: graph.ID(b)}, Attrs: attrs}
}

func TestLinksMatchRegardlessOfEndOrder(t *testing.T) {
	req.Verifies(t, "NETMAP-R77")

	reg, err := types.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	routers := func(names ...string) []importer.NodeEntry {
		var out []importer.NodeEntry
		for _, n := range names {
			out = append(out, node(n, "router", observed("hostname", n)))
		}
		return out
	}
	ifaces := []importer.NodeEntry{
		node("i1", "interface", observed("device", "core1"), observed("name", "eth0")),
		node("i2", "interface", observed("device", "core2"), observed("name", "eth1")),
	}
	cases := []struct {
		name         string
		nodes        []importer.NodeEntry
		first, other importer.LinkEntry
		// stored holds values the graph link must hold after the second
		// import, named from the first import's point of view.
		stored []graph.AttrValue
	}{
		{
			"ethernet-link", ifaces,
			link("l", "ethernet-link", graph.Physical, "i1", "i2",
				observed("a-device", "core1"), observed("a-interface", "eth0"), observed("b-device", "core2"), observed("b-interface", "eth1")),
			link("l", "ethernet-link", graph.Physical, "i2", "i1",
				observed("a-device", "core2"), observed("a-interface", "eth1"), observed("b-device", "core1"), observed("b-interface", "eth0"),
				observed("speed-mbps", "10000")),
			[]graph.AttrValue{observed("a-device", "core1"), observed("b-interface", "eth1"), observed("speed-mbps", "10000")},
		},
		{
			"bgp-session", routers("core1", "core2"),
			link("s", "bgp-session", graph.L3, "core1", "core2",
				observed("local-address", "10.0.0.1"), observed("peer-address", "10.0.0.2"), observed("local-as", "65001")),
			link("s", "bgp-session", graph.L3, "core2", "core1",
				observed("local-address", "10.0.0.2"), observed("peer-address", "10.0.0.1"), observed("local-as", "65002"), observed("peer-as", "65001")),
			[]graph.AttrValue{observed("local-address", "10.0.0.1"), observed("peer-address", "10.0.0.2"), observed("local-as", "65001"), observed("peer-as", "65002")},
		},
		{
			"vxlan-tunnel", routers("leaf1", "leaf2"),
			link("v", "vxlan-tunnel", graph.Overlay, "leaf1", "leaf2",
				observed("source-vtep", "10.1.0.1"), observed("remote-vtep", "10.1.0.2"), observed("vni", "100")),
			link("v", "vxlan-tunnel", graph.Overlay, "leaf2", "leaf1",
				observed("source-vtep", "10.1.0.2"), observed("remote-vtep", "10.1.0.1"), observed("vni", "100")),
			[]graph.AttrValue{observed("source-vtep", "10.1.0.1"), observed("remote-vtep", "10.1.0.2")},
		},
		{
			"fibre-span without declared ends", routers("roadm1", "roadm2"),
			link("f", "fibre-span", graph.Optical, "roadm1", "roadm2", observed("span-id", "SP-1")),
			link("f", "fibre-span", graph.Optical, "roadm2", "roadm1", observed("span-id", "SP-1"), observed("length-m", "1200")),
			[]graph.AttrValue{observed("length-m", "1200")},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := graph.New(reg)
			p := merged(t, g, reg, importer.Fragment{Nodes: tc.nodes, Links: []importer.LinkEntry{tc.first}})
			id := p.IDs[tc.first.Link.ID]
			p = merged(t, g, reg, importer.Fragment{Nodes: tc.nodes, Links: []importer.LinkEntry{tc.other}})
			if len(p.Links) != 1 || p.Links[0].New || p.Links[0].Link.ID != id {
				t.Fatalf("plan links %+v; want a match of %q", p.Links, id)
			}
			if n := len(g.Links()); n != 1 {
				t.Fatalf("graph has %d links; want 1", n)
			}
			l, _ := g.Link(id)
			if l.A != p.IDs[tc.first.Link.A] || l.B != p.IDs[tc.first.Link.B] {
				t.Errorf("link connects %q and %q; want the ends of the first import", l.A, l.B)
			}
			for _, v := range tc.stored {
				wantAttr(t, g, id, v.State, v.Name, v.Value, v.Source)
			}
		})
	}

	t.Run("swapped values with ends in the first order", func(t *testing.T) {
		g := graph.New(reg)
		first := link("l", "ethernet-link", graph.Physical, "i1", "i2",
			observed("a-device", "core1"), observed("a-interface", "eth0"), observed("b-device", "core2"), observed("b-interface", "eth1"))
		merged(t, g, reg, importer.Fragment{Nodes: ifaces, Links: []importer.LinkEntry{first}})
		other := link("l", "ethernet-link", graph.Physical, "i1", "i2",
			observed("a-device", "core2"), observed("a-interface", "eth1"), observed("b-device", "core1"), observed("b-interface", "eth0"))
		if _, err := merge.Compute(g, reg, importer.Fragment{Nodes: ifaces, Links: []importer.LinkEntry{other}}); !errors.Is(err, merge.ErrEndsDiffer) {
			t.Fatalf("Compute = %v; want %v", err, merge.ErrEndsDiffer)
		}
	})

	t.Run("one link from both ends in one fragment", func(t *testing.T) {
		g := graph.New(reg)
		_, err := merge.Compute(g, reg, importer.Fragment{Nodes: routers("core1", "core2"), Links: []importer.LinkEntry{
			link("s1", "bgp-session", graph.L3, "core1", "core2", observed("local-address", "10.0.0.1"), observed("peer-address", "10.0.0.2")),
			link("s2", "bgp-session", graph.L3, "core2", "core1", observed("local-address", "10.0.0.2"), observed("peer-address", "10.0.0.1")),
		}})
		if !errors.Is(err, merge.ErrDuplicateIdentity) {
			t.Fatalf("Compute = %v; want %v", err, merge.ErrDuplicateIdentity)
		}
	})
}
