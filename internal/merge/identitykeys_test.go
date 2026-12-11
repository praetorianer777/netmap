package merge_test

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const twoKeyTypes = `
types:
  - name: switch
    kind: node
    layer: physical
    identity: [[serial], [hostname, site]]
    attributes:
      - {name: serial}
      - {name: hostname}
      - {name: site}
      - {name: os-version}
`

func TestMatchByAnyIdentityKey(t *testing.T) {
	req.Verifies(t, "NETMAP-R56")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(twoKeyTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	setup := func(t *testing.T) *graph.Graph {
		t.Helper()
		g := graph.New(reg)
		mustAddNode(t, g, "sw1", "switch", observed("serial", "S1"))
		mustAddNode(t, g, "sw2", "switch", intended("hostname", "core2"), intended("site", "fra1"))
		return g
	}
	matchedInto := func(t *testing.T, g *graph.Graph, frag importer.Fragment, want graph.ID) {
		t.Helper()
		p := merged(t, g, reg, frag)
		if len(p.Nodes) != 1 || p.Nodes[0].New || p.Nodes[0].Node.ID != want {
			t.Fatalf("plan nodes %+v; want one match of %q", p.Nodes, want)
		}
		if n := len(g.Nodes()); n != 2 {
			t.Fatalf("graph has nodes %v; want the two it had", nodeIDs(g))
		}
	}

	t.Run("match by first key", func(t *testing.T) {
		g := setup(t)
		matchedInto(t, g, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", observed("serial", "S1"), observed("os-version", "9.3")),
		}}, "sw1")
		wantAttr(t, g, "sw1", graph.Observed, "os-version", "9.3", snmp)
	})
	t.Run("match by second key only", func(t *testing.T) {
		g := setup(t)
		matchedInto(t, g, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", observed("serial", "S2"), observed("hostname", "core2"), observed("site", "fra1")),
		}}, "sw2")
		wantAttr(t, g, "sw2", graph.Observed, "serial", "S2", snmp)
	})
	t.Run("match by second key without first key", func(t *testing.T) {
		g := setup(t)
		matchedInto(t, g, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", intended("hostname", "core2"), intended("site", "fra1"), intended("os-version", "9.3")),
		}}, "sw2")
	})
	t.Run("keys pointing to different elements conflict", func(t *testing.T) {
		g := setup(t)
		_, err := merge.Compute(g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", observed("serial", "S1"), observed("hostname", "core2"), observed("site", "fra1")),
		}})
		if !errors.Is(err, merge.ErrKeysDisagree) || !errors.Is(err, merge.ErrAmbiguous) {
			t.Fatalf("Compute = %v; want ErrKeysDisagree wrapping ErrAmbiguous", err)
		}
	})
	t.Run("partly given key matches nothing", func(t *testing.T) {
		g := setup(t)
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", observed("serial", "S9"), observed("hostname", "core2")),
		}})
		if len(p.Nodes) != 1 || !p.Nodes[0].New || p.Nodes[0].Node.ID != "switch:S9" {
			t.Fatalf("plan nodes %+v; want new node switch:S9", p.Nodes)
		}
	})
	t.Run("no complete key", func(t *testing.T) {
		g := setup(t)
		_, err := merge.Compute(g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", observed("hostname", "core2"), observed("os-version", "9.3")),
		}})
		if !errors.Is(err, merge.ErrNoIdentity) {
			t.Fatalf("Compute = %v; want ErrNoIdentity", err)
		}
	})
	t.Run("new ID from first complete key", func(t *testing.T) {
		g := setup(t)
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", intended("hostname", "edge1"), intended("site", "ber1")),
		}})
		if len(p.Nodes) != 1 || p.Nodes[0].Node.ID != merge.NewID("switch", "edge1", "ber1") {
			t.Fatalf("plan nodes %+v; want new node %q", p.Nodes, merge.NewID("switch", "edge1", "ber1"))
		}
	})
	t.Run("fragment elements sharing any key are duplicates", func(t *testing.T) {
		g := setup(t)
		_, err := merge.Compute(g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", observed("serial", "S7"), observed("hostname", "edge1"), observed("site", "ber1")),
			node("y", "switch", intended("hostname", "edge1"), intended("site", "ber1")),
		}})
		if !errors.Is(err, merge.ErrDuplicateIdentity) {
			t.Fatalf("Compute = %v; want ErrDuplicateIdentity", err)
		}
	})
}
