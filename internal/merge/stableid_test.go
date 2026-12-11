package merge_test

import (
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestElementIDStableWhenPrimaryKeyArrivesLater(t *testing.T) {
	req.Verifies(t, "NETMAP-R90")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(twoKeyTypes + `
  - name: cable
    kind: link
    layer: physical
    identity: [label]
    attributes:
      - {name: label}
`)}})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(reg)
	p := merged(t, g, reg, importer.Fragment{
		Nodes: []importer.NodeEntry{
			node("a", "switch", intended("hostname", "edge1"), intended("site", "ber1")),
			node("b", "switch", intended("serial", "S2")),
		},
		Links: []importer.LinkEntry{cable("c", "a", "b", intended("label", "C-1"))},
	})
	id := p.IDs["a"]
	if want := merge.NewID("switch", "edge1", "ber1"); id != want {
		t.Fatalf("first import created %q; want %q, from the second key", id, want)
	}
	cableID := p.IDs["c"]

	p = merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
		node("x", "switch", observed("serial", "S1"), observed("hostname", "edge1"), observed("site", "ber1")),
	}})
	if len(p.Nodes) != 1 || p.Nodes[0].New || p.Nodes[0].Node.ID != id {
		t.Fatalf("plan nodes %+v; want a match of %q", p.Nodes, id)
	}
	if _, ok := g.Node(merge.NewID("switch", "S1")); ok {
		t.Fatalf("graph has a node with the ID of the primary key: %v", nodeIDs(g))
	}
	if len(g.Nodes()) != 2 {
		t.Fatalf("graph has nodes %v; want the two it had", nodeIDs(g))
	}
	wantAttr(t, g, id, graph.Observed, "serial", "S1", snmp)
	if l, ok := g.Link(cableID); !ok || l.A != id {
		t.Fatalf("link %q = %+v, %v; want it to still start at %q", cableID, l, ok, id)
	}

	p = merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
		node("y", "switch", observed("serial", "S1"), observed("os-version", "9.3")),
	}})
	if len(p.Nodes) != 1 || p.Nodes[0].New || p.Nodes[0].Node.ID != id {
		t.Fatalf("import by the primary key alone: plan nodes %+v; want a match of %q", p.Nodes, id)
	}
	wantAttr(t, g, id, graph.Observed, "os-version", "9.3", snmp)
}
