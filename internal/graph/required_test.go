package graph_test

import (
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const requiredTypes = `
types:
  - name: router
    kind: node
    layer: physical
    identity: [hostname]
    attributes:
      - {name: hostname, required: true}
      - {name: asn, type: integer, required: true}
      - {name: vendor}
  - name: patch-panel
    kind: node
    layer: physical
    identity: [[label], [asset-tag]]
    attributes:
      - {name: label}
      - {name: asset-tag}
  - name: cable
    kind: link
    layer: physical
    identity: [label]
    attributes:
      - {name: label, required: true}
      - {name: length-m, type: integer}
  - name: jumper
    kind: link
    layer: physical
    identity: [[label], [asset-tag]]
    attributes:
      - {name: label}
      - {name: asset-tag}
`

func TestRequiredAttributeMissing(t *testing.T) {
	req.Verifies(t, "NETMAP-R49")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(requiredTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	intended := func(name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Intended, Value: value, Source: "importer:netplan"}
	}
	observed := func(name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Observed, Value: value, Source: "collector:snmp"}
	}
	setup := func(t *testing.T) *graph.Graph {
		t.Helper()
		g := graph.New(reg)
		for _, id := range []graph.ID{"r1", "r2"} {
			err := g.AddNode(graph.Node{ID: id, Type: "router", Layer: graph.Physical},
				intended("hostname", string(id)), intended("asn", "65000"))
			if err != nil {
				t.Fatal(err)
			}
		}
		return g
	}
	router := graph.Node{ID: "x", Type: "router", Layer: graph.Physical}
	cable := graph.Link{ID: "x", Type: "cable", Layer: graph.Physical, A: "r1", B: "r2"}
	attrNames := []string{"hostname", "asn", "vendor", "label", "length-m"}

	for _, tc := range []struct {
		name string
		add  func(*graph.Graph) error
		want error
	}{
		{"node without any value", func(g *graph.Graph) error {
			return g.AddNode(router)
		}, graph.ErrMissingRequired},
		{"node lacking one required value", func(g *graph.Graph) error {
			return g.AddNode(router, intended("hostname", "x"), observed("vendor", "acme"))
		}, graph.ErrMissingRequired},
		{"node with only optional values", func(g *graph.Graph) error {
			return g.AddNode(router, intended("vendor", "acme"))
		}, graph.ErrMissingRequired},
		{"link without any value", func(g *graph.Graph) error {
			return g.AddLink(cable)
		}, graph.ErrMissingRequired},
		{"link with only optional values", func(g *graph.Graph) error {
			return g.AddLink(cable, observed("length-m", "3"))
		}, graph.ErrMissingRequired},
		{"node with an invalid required value", func(g *graph.Graph) error {
			return g.AddNode(router, intended("hostname", "x"), intended("asn", "AS65000"))
		}, graph.ErrInvalidValue},
		{"node with one invalid value among valid ones", func(g *graph.Graph) error {
			return g.AddNode(router, intended("hostname", "x"), intended("asn", "1"), observed("vendor", "acme"), observed("asn", "one"))
		}, graph.ErrInvalidValue},
		{"link with an invalid value", func(g *graph.Graph) error {
			return g.AddLink(cable, intended("label", "c-1"), intended("length-m", "3.5"))
		}, graph.ErrInvalidValue},
		{"undeclared attribute", func(g *graph.Graph) error {
			return g.AddNode(router, intended("hostname", "x"), intended("asn", "1"), intended("mtu", "1500"))
		}, graph.ErrUndeclaredAttribute},
		{"value without source", func(g *graph.Graph) error {
			return g.AddNode(router, intended("hostname", "x"), graph.AttrValue{Name: "asn", State: graph.Intended, Value: "1"})
		}, graph.ErrNoSource},
		{"value in an unknown state", func(g *graph.Graph) error {
			return g.AddLink(cable, graph.AttrValue{Name: "label", State: "planned", Value: "c-1", Source: "user:alice"})
		}, graph.ErrInvalidState},
		{"one attribute twice in the same state", func(g *graph.Graph) error {
			return g.AddLink(cable, intended("label", "c-1"), intended("label", "c-2"))
		}, graph.ErrDuplicateValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := setup(t)
			future := time.Now().Add(time.Hour)
			before := g.At(future)
			if err := tc.add(g); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			for _, gr := range []*graph.Graph{g, g.At(future)} {
				if _, ok := gr.Node("x"); ok {
					t.Error("rejected element stored as a node")
				}
				if _, ok := gr.Link("x"); ok {
					t.Error("rejected element stored as a link")
				}
				for _, name := range attrNames {
					for _, state := range []graph.State{graph.Intended, graph.Observed} {
						if v, ok := gr.Attr("x", state, name); ok {
							t.Errorf("rejected element left %s %q = %+v", state, name, v)
						}
					}
				}
				if len(gr.Nodes()) != len(before.Nodes()) || len(gr.Links()) != len(before.Links()) {
					t.Errorf("graph changed: %d nodes, %d links, want %d, %d",
						len(gr.Nodes()), len(gr.Links()), len(before.Nodes()), len(before.Links()))
				}
			}
			if err := g.AddLink(cable, intended("label", "c-1")); err != nil {
				t.Errorf("identifier not free after rejection: %v", err)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		attrs []graph.AttrValue
	}{
		{"required values intended only", []graph.AttrValue{intended("hostname", "x"), intended("asn", "65001")}},
		{"required values observed only", []graph.AttrValue{observed("hostname", "x"), observed("asn", "65001")}},
		{"required values in mixed states", []graph.AttrValue{intended("hostname", "x"), observed("asn", "65001")}},
		{"required and optional values", []graph.AttrValue{
			intended("hostname", "x"), observed("hostname", "x.fra1"), intended("asn", "65001"), observed("vendor", "acme"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := setup(t)
			if err := g.AddNode(router, tc.attrs...); err != nil {
				t.Fatal(err)
			}
			for _, a := range tc.attrs {
				if v, ok := g.Attr("x", a.State, a.Name); !ok || v.Value != a.Value || v.Source != a.Source {
					t.Errorf("%s %q: got %+v, %v, want %q from %q", a.State, a.Name, v, ok, a.Value, a.Source)
				}
			}
		})
	}

	t.Run("link with its required value", func(t *testing.T) {
		g := setup(t)
		if err := g.AddLink(cable, observed("label", "c-1")); err != nil {
			t.Fatal(err)
		}
		if v, ok := g.Attr("x", graph.Observed, "label"); !ok || v.Value != "c-1" {
			t.Errorf("label: got %+v, %v", v, ok)
		}
	})

	t.Run("types without required attributes need no values", func(t *testing.T) {
		g := setup(t)
		if err := g.AddNode(graph.Node{ID: "pp1", Type: "patch-panel", Layer: graph.Physical}); err != nil {
			t.Errorf("node: %v", err)
		}
		if err := g.AddLink(graph.Link{ID: "j1", Type: "jumper", Layer: graph.Physical, A: "r1", B: "pp1"}); err != nil {
			t.Errorf("link: %v", err)
		}
		if err := g.AddLink(graph.Link{ID: "j2", Type: "jumper", Layer: graph.Physical, A: "r2", B: "pp1"}, intended("label", "j-2")); err != nil {
			t.Errorf("link with an optional value: %v", err)
		}
	})

	t.Run("past graphs show the element with its initial values", func(t *testing.T) {
		t1 := time.Now().Add(-time.Hour)
		g := setup(t)
		if err := g.AddNode(router, intended("hostname", "x"), observed("asn", "65001")); err != nil {
			t.Fatal(err)
		}
		if err := g.AddLink(graph.Link{ID: "c1", Type: "cable", Layer: graph.Physical, A: "r1", B: "x"}, intended("label", "c-1")); err != nil {
			t.Fatal(err)
		}
		added, _ := g.Attr("x", graph.Intended, "hostname")
		if added.At.IsZero() {
			t.Fatal("initial value has no time")
		}
		if v, _ := g.Attr("x", graph.Observed, "asn"); !v.At.Equal(added.At) {
			t.Errorf("initial values stored at different times: %v and %v", v.At, added.At)
		}

		at := g.At(added.At)
		if _, ok := at.Node("x"); !ok {
			t.Fatal("node missing at the time it was added")
		}
		if v, ok := at.Attr("x", graph.Intended, "hostname"); !ok || v.Value != "x" || v.Source != "importer:netplan" || !v.At.Equal(added.At) {
			t.Errorf("hostname at add time: got %+v, %v", v, ok)
		}
		if v, ok := at.Attr("x", graph.Observed, "asn"); !ok || v.Value != "65001" || v.Source != "collector:snmp" {
			t.Errorf("asn at add time: got %+v, %v", v, ok)
		}
		if err := g.SetAttr("x", graph.Intended, "hostname", "x.fra1", "user:alice"); err != nil {
			t.Fatal(err)
		}
		if v, _ := g.At(added.At).Attr("x", graph.Intended, "hostname"); v.Value != "x" {
			t.Errorf("later change rewrote the initial value in history: got %+v", v)
		}
		link := g.At(time.Now().Add(time.Hour))
		if v, ok := link.Attr("c1", graph.Intended, "label"); !ok || v.Value != "c-1" {
			t.Errorf("link label in past graph: got %+v, %v", v, ok)
		}

		early := g.At(t1)
		if _, ok := early.Node("x"); ok {
			t.Error("node present before it was added")
		}
		if v, ok := early.Attr("x", graph.Intended, "hostname"); ok {
			t.Errorf("value present before its node was added: %+v", v)
		}
		if err := early.AddNode(router); !errors.Is(err, graph.ErrMissingRequired) {
			t.Errorf("past graph without required values: got %v, want ErrMissingRequired", err)
		}
	})

	t.Run("built-in types require their identity", func(t *testing.T) {
		builtin, err := types.Builtin()
		if err != nil {
			t.Fatal(err)
		}
		g := graph.New(builtin)
		if err := g.AddNode(graph.Node{ID: "r1", Type: "router", Layer: graph.Physical}); !errors.Is(err, graph.ErrMissingRequired) {
			t.Errorf("router without hostname: got %v, want ErrMissingRequired", err)
		}
		if err := g.AddNode(graph.Node{ID: "r1", Type: "router", Layer: graph.Physical}, intended("hostname", "r1.fra1")); err != nil {
			t.Errorf("router with hostname: %v", err)
		}
	})
}
