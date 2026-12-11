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

const typedIdentityTypes = `
types:
  - name: nic
    kind: node
    layer: physical
    identity: [[mac]]
    attributes:
      - {name: mac, type: mac-address}
      - {name: speed}
  - name: host
    kind: node
    layer: physical
    identity: [[address], [name]]
    attributes:
      - {name: address, type: ip-address}
      - {name: name}
`

func TestIdentityValuesCompareByType(t *testing.T) {
	req.Verifies(t, "NETMAP-R135")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(typedIdentityTypes)}})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("MAC written differently matches the known element", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "nic1", "nic", observed("mac", "AA-BB-CC-00-11-22"))
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "nic", intended("mac", "aa:bb:cc:00:11:22"), intended("speed", "10G")),
		}})
		if len(p.Nodes) != 1 || p.Nodes[0].New || p.Nodes[0].Node.ID != "nic1" {
			t.Fatalf("plan nodes %+v; want a match of nic1", p.Nodes)
		}
		if n := len(g.Nodes()); n != 1 {
			t.Fatalf("graph has nodes %v; want nic1 only", nodeIDs(g))
		}
		wantAttr(t, g, "nic1", graph.Intended, "speed", "10G", netplan)
	})
	t.Run("IPv6 written differently matches the known element", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "h1", "host", observed("address", "2001:0db8::0001"))
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "host", intended("address", "2001:db8::1")),
		}})
		if len(p.Nodes) != 1 || p.Nodes[0].New || p.Nodes[0].Node.ID != "h1" {
			t.Fatalf("plan nodes %+v; want a match of h1", p.Nodes)
		}
	})
	t.Run("strings still compare exactly", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "h1", "host", observed("name", "Core1"))
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "host", intended("name", "core1")),
		}})
		if len(p.Nodes) != 1 || !p.Nodes[0].New {
			t.Fatalf("plan nodes %+v; want a new node", p.Nodes)
		}
	})
	t.Run("duplicate in fragment found by type", func(t *testing.T) {
		g := graph.New(reg)
		_, err := merge.Compute(g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("a", "nic", intended("mac", "AA-BB-CC-00-11-22")),
			node("b", "nic", observed("mac", "aabb.cc00.1122")),
		}})
		if !errors.Is(err, merge.ErrDuplicateIdentity) {
			t.Fatalf("Compute = %v; want ErrDuplicateIdentity", err)
		}
	})
}
