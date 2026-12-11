package merge_test

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const mergeTypes = `
types:
  - name: router
    kind: node
    layer: physical
    identity: [serial]
    attributes:
      - {name: serial}
      - {name: hostname}
      - {name: os-version}
  - name: switch
    kind: node
    layer: physical
    identity: [serial]
    attributes:
      - {name: serial}
  - name: cable
    kind: link
    layer: physical
    identity: [label]
    attributes:
      - {name: label, required: true}
      - {name: length-m, type: integer}
`

const (
	netplan = "importer:netplan"
	snmp    = "collector:snmp"
)

func registry(t *testing.T) *types.Registry {
	t.Helper()
	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(mergeTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func intended(name, value string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Intended, Value: value, Source: netplan}
}

func observed(name, value string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Observed, Value: value, Source: snmp}
}

func node(id, typ string, attrs ...graph.AttrValue) importer.NodeEntry {
	return importer.NodeEntry{Node: graph.Node{ID: graph.ID(id), Type: typ, Layer: graph.Physical}, Attrs: attrs}
}

func cable(id, a, b string, attrs ...graph.AttrValue) importer.LinkEntry {
	return importer.LinkEntry{
		Link:  graph.Link{ID: graph.ID(id), Type: "cable", Layer: graph.Physical, A: graph.ID(a), B: graph.ID(b)},
		Attrs: attrs,
	}
}

func mustAddNode(t *testing.T, g *graph.Graph, id, typ string, attrs ...graph.AttrValue) {
	t.Helper()
	if err := g.AddNode(graph.Node{ID: graph.ID(id), Type: typ, Layer: graph.Physical}, attrs...); err != nil {
		t.Fatal(err)
	}
}

func merged(t *testing.T, g *graph.Graph, reg *types.Registry, frag importer.Fragment) merge.Plan {
	t.Helper()
	p, err := merge.Compute(g, reg, frag)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if err := merge.Apply(g, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return p
}

func wantAttr(t *testing.T, g *graph.Graph, id graph.ID, state graph.State, name, value, source string) {
	t.Helper()
	v, ok := g.Attr(id, state, name)
	if !ok || v.Value != value || v.Source != source {
		t.Errorf("Attr(%q, %s, %q) = %+v, %v; want %q from %q", id, state, name, v, ok, value, source)
	}
}

func nodeIDs(g *graph.Graph) []graph.ID {
	var ids []graph.ID
	for _, n := range g.Nodes() {
		ids = append(ids, n.ID)
	}
	return ids
}

func TestMatchByIdentityKey(t *testing.T) {
	req.Verifies(t, "NETMAP-R24")
	reg := registry(t)

	t.Run("same identity merges into existing node", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "r1", "router", intended("serial", "S1"), intended("hostname", "core1"))
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "router", observed("serial", "S1"), observed("os-version", "7.1")),
		}})
		if got := nodeIDs(g); len(got) != 1 || got[0] != "r1" {
			t.Fatalf("nodes = %v; want [r1]", got)
		}
		if p.IDs["x"] != "r1" || p.Nodes[0].New {
			t.Errorf("plan = %+v; want x merged into r1", p)
		}
		wantAttr(t, g, "r1", graph.Intended, "serial", "S1", netplan)
		wantAttr(t, g, "r1", graph.Intended, "hostname", "core1", netplan)
		wantAttr(t, g, "r1", graph.Observed, "serial", "S1", snmp)
		wantAttr(t, g, "r1", graph.Observed, "os-version", "7.1", snmp)
	})

	t.Run("different identity adds a node", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "r1", "router", intended("serial", "S1"))
		p := merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "router", observed("serial", "S2")),
		}})
		if got := nodeIDs(g); len(got) != 2 || got[0] != "r1" || got[1] != "router:S2" {
			t.Fatalf("nodes = %v; want [r1 router:S2]", got)
		}
		if !p.Nodes[0].New {
			t.Errorf("plan = %+v; want a new node", p)
		}
		wantAttr(t, g, "router:S2", graph.Observed, "serial", "S2", snmp)
		if _, ok := g.Attr("r1", graph.Observed, "serial"); ok {
			t.Error("r1 got an observed serial from an unrelated node")
		}
	})

	t.Run("same identity of another type adds a node", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "r1", "router", intended("serial", "S1"))
		merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "switch", observed("serial", "S1")),
		}})
		if got := nodeIDs(g); len(got) != 2 || got[0] != "r1" || got[1] != "switch:S1" {
			t.Fatalf("nodes = %v; want [r1 switch:S1]", got)
		}
		if _, ok := g.Attr("r1", graph.Observed, "serial"); ok {
			t.Error("r1 got a value from a switch")
		}
	})

	t.Run("several matching nodes are reported", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "r1", "router", intended("serial", "S1"))
		mustAddNode(t, g, "r2", "router", observed("serial", "S1"))
		_, err := merge.Compute(g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "router", intended("serial", "S1")),
		}})
		if !errors.Is(err, merge.ErrAmbiguous) || !strings.Contains(err.Error(), `"r1", "r2"`) {
			t.Fatalf("Compute = %v; want ErrAmbiguous naming r1 and r2", err)
		}
	})

	t.Run("link ends are remapped onto merged nodes", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "r1", "router", intended("serial", "S1"))
		p := merged(t, g, reg, importer.Fragment{
			Nodes: []importer.NodeEntry{
				node("a", "router", observed("serial", "S1")),
				node("b", "router", observed("serial", "S2")),
			},
			Links:     []importer.LinkEntry{cable("c", "a", "b", observed("label", "C-7"))},
			RidesOver: []importer.RidesOver{{Upper: "c", Lower: "a"}},
		})
		l, ok := g.Link("cable:C-7")
		if !ok || l.A != "r1" || l.B != "router:S2" {
			t.Fatalf("Link(cable:C-7) = %+v, %v; want r1 to router:S2", l, ok)
		}
		if p.IDs["c"] != "cable:C-7" {
			t.Errorf("IDs[c] = %q; want cable:C-7", p.IDs["c"])
		}
		if got := g.RidesOver("cable:C-7"); len(got) != 1 || got[0] != "r1" {
			t.Errorf("RidesOver(cable:C-7) = %v; want [r1]", got)
		}
	})

	t.Run("computing a plan leaves the graph alone", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "r1", "router", intended("serial", "S1"))
		p, err := merge.Compute(g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "router", observed("serial", "S1"), observed("hostname", "core1")),
			node("y", "router", observed("serial", "S2")),
		}})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Nodes) != 2 || len(g.Nodes()) != 1 {
			t.Fatalf("plan %+v, graph nodes %v; want two planned nodes and an unchanged graph", p, nodeIDs(g))
		}
		if _, ok := g.Attr("r1", graph.Observed, "hostname"); ok {
			t.Error("Compute set a value")
		}
	})
}

func TestComputeRejects(t *testing.T) {
	reg := registry(t)
	g := graph.New(reg)
	mustAddNode(t, g, "r1", "router", intended("serial", "S1"))
	mustAddNode(t, g, "r2", "router", intended("serial", "S2"))
	if err := g.AddLink(graph.Link{ID: "l1", Type: "cable", Layer: graph.Physical, A: "r1", B: "r2"}, intended("label", "C-1")); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		frag importer.Fragment
		want error
	}{
		{"two fragment nodes with one identity", importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "router", observed("serial", "S9")),
			node("y", "router", intended("serial", "S9")),
		}}, merge.ErrDuplicateIdentity},
		{"no identity value", importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "router", observed("hostname", "core1")),
		}}, merge.ErrNoIdentity},
		{"matched link with other ends", importer.Fragment{
			Nodes: []importer.NodeEntry{node("a", "router", observed("serial", "S1")), node("b", "router", observed("serial", "S3"))},
			Links: []importer.LinkEntry{cable("c", "a", "b", observed("label", "C-1"))},
		}, merge.ErrEndsDiffer},
		{"undefined type", importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "toaster", observed("serial", "S1")),
		}}, graph.ErrUndefinedType},
		{"layer other than the type's", importer.Fragment{Nodes: []importer.NodeEntry{
			{Node: graph.Node{ID: "x", Type: "router", Layer: graph.Cloud}, Attrs: []graph.AttrValue{observed("serial", "S9")}},
		}}, graph.ErrLayerMismatch},
		{"invalid value", importer.Fragment{
			Nodes: []importer.NodeEntry{node("a", "router", observed("serial", "S1"))},
			Links: []importer.LinkEntry{cable("c", "a", "a", observed("label", "C-2"), intended("length-m", "long"))},
		}, graph.ErrInvalidValue},
		{"link without identity", importer.Fragment{
			Nodes: []importer.NodeEntry{node("a", "router", observed("serial", "S1"))},
			Links: []importer.LinkEntry{{Link: graph.Link{ID: "c", Type: "cable", Layer: graph.Physical, A: "a", B: "a"}}},
		}, merge.ErrNoIdentity},
		{"link end outside fragment", importer.Fragment{
			Links: []importer.LinkEntry{cable("c", "a", "b", observed("label", "C-3"))},
		}, graph.ErrUnknownNode},
		{"duplicate fragment ID", importer.Fragment{Nodes: []importer.NodeEntry{
			node("x", "router", observed("serial", "S7")),
			node("x", "router", observed("serial", "S8")),
		}}, graph.ErrDuplicateID},
		{"rides-over cycle", importer.Fragment{
			Nodes:     []importer.NodeEntry{node("a", "router", observed("serial", "S1")), node("b", "router", observed("serial", "S2"))},
			RidesOver: []importer.RidesOver{{Upper: "a", Lower: "b"}, {Upper: "b", Lower: "a"}},
		}, graph.ErrCycle},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(g.Nodes())
			if _, err := merge.Compute(g, reg, tc.frag); !errors.Is(err, tc.want) {
				t.Fatalf("Compute = %v; want %v", err, tc.want)
			}
			if len(g.Nodes()) != before {
				t.Fatal("Compute changed the graph")
			}
		})
	}
}

func TestNewIDAvoidsTakenIDs(t *testing.T) {
	reg := registry(t)
	g := graph.New(reg)
	mustAddNode(t, g, "router:S1", "router", intended("serial", "renamed"))
	merged(t, g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
		node("x", "router", observed("serial", "S1")),
		node("y", "router", observed("serial", "a/b:c")),
	}})
	for _, id := range []graph.ID{"router:S1#2", "router:a%2Fb%3Ac"} {
		if _, ok := g.Node(id); !ok {
			t.Errorf("no node %q; nodes %v", id, nodeIDs(g))
		}
	}
}

func TestMergingTwiceChangesNothing(t *testing.T) {
	reg := registry(t)
	g := graph.New(reg)
	frag := importer.Fragment{
		Nodes: []importer.NodeEntry{
			node("a", "router", observed("serial", "S1")),
			node("b", "router", observed("serial", "S2")),
		},
		Links:     []importer.LinkEntry{cable("c", "a", "b", observed("label", "C-7"))},
		RidesOver: []importer.RidesOver{{Upper: "c", Lower: "a"}},
	}
	merged(t, g, reg, frag)
	p, err := merge.Compute(g, reg, frag)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Empty() {
		t.Fatalf("second plan = %+v; want empty", p)
	}
}

func TestApplyRejectsStalePlan(t *testing.T) {
	reg := registry(t)
	g := graph.New(reg)
	p, err := merge.Compute(g, reg, importer.Fragment{Nodes: []importer.NodeEntry{
		node("x", "router", observed("serial", "S1")),
	}})
	if err != nil {
		t.Fatal(err)
	}
	mustAddNode(t, g, "router:S1", "router", intended("serial", "S1"))
	if err := merge.Apply(g, p); !errors.Is(err, merge.ErrStale) {
		t.Fatalf("Apply = %v; want ErrStale", err)
	}
}
