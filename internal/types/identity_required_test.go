package types_test

import (
	"errors"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestIdentityKeyAttributesAreRequired(t *testing.T) {
	req.Verifies(t, "NETMAP-R72")

	r, err := types.Load(fstest.MapFS{"x.yaml": {Data: []byte(`
types:
  - name: shelf
    kind: node
    layer: optical
    identity: [site, rack, slot]
    attributes:
      - {name: vendor}
      - {name: site}
      - {name: rack, required: true}
      - {name: slot, type: integer}
  - name: span
    kind: link
    layer: optical
    identity: [span-id]
    attributes:
      - {name: span-id}
      - {name: length-km, type: integer}
  - name: switch
    kind: node
    layer: physical
    identity: [[serial], [hostname, site]]
    attributes:
      - {name: serial}
      - {name: hostname}
      - {name: site}
      - {name: os-version}
`)}})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	shelf, _ := r.NodeType("shelf")
	for _, a := range shelf.Attributes {
		if want := a.Name != "vendor"; a.Required != want {
			t.Errorf("shelf attribute %q: Required = %v; want %v", a.Name, a.Required, want)
		}
	}
	for _, tc := range []struct {
		typeName string
		want     []string
	}{
		{"shelf", []string{"site", "rack", "slot"}},
		{"span", []string{"span-id"}},
	} {
		if got := r.Required(tc.typeName); !slices.Equal(got, tc.want) {
			t.Errorf("Required(%q) = %q; want %q", tc.typeName, got, tc.want)
		}
	}

	value := func(name, v string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Observed, Value: v, Source: "collector:snmp"}
	}
	g := graph.New(r)
	for _, tc := range []struct {
		desc  string
		attrs []graph.AttrValue
	}{
		{"no identity value", []graph.AttrValue{value("vendor", "acme")}},
		{"identity value not marked required missing", []graph.AttrValue{value("site", "fra1"), value("rack", "r3")}},
		{"identity value marked required missing", []graph.AttrValue{value("site", "fra1"), value("slot", "4")}},
	} {
		if err := g.AddNode(graph.Node{ID: "s0", Type: "shelf", Layer: graph.Optical}, tc.attrs...); !errors.Is(err, graph.ErrMissingRequired) {
			t.Errorf("shelf with %s: got %v; want ErrMissingRequired", tc.desc, err)
		}
	}
	for _, id := range []graph.ID{"s1", "s2"} {
		if err := g.AddNode(graph.Node{ID: id, Type: "shelf", Layer: graph.Optical},
			value("site", "fra1"), value("rack", "r3"), value("slot", string(id[1]))); err != nil {
			t.Fatalf("shelf %q with all identity values: %v", id, err)
		}
	}
	if err := g.AddLink(graph.Link{ID: "x0", Type: "span", Layer: graph.Optical, A: "s1", B: "s2"},
		value("length-km", "40")); !errors.Is(err, graph.ErrMissingRequired) {
		t.Errorf("span without span-id: got %v; want ErrMissingRequired", err)
	}
	if err := g.AddLink(graph.Link{ID: "x1", Type: "span", Layer: graph.Optical, A: "s1", B: "s2"},
		value("span-id", "SP-1")); err != nil {
		t.Errorf("span with span-id: %v", err)
	}
	if err := g.RemoveAttr("x1", "span-id", graph.Observed, ""); !errors.Is(err, graph.ErrMissingRequired) {
		t.Errorf("removing the last span-id value: got %v; want ErrMissingRequired", err)
	}

	t.Run("several keys need one complete key", func(t *testing.T) {
		req.Verifies(t, "NETMAP-R130")

		if got := r.Required("switch"); len(got) != 0 {
			t.Errorf("Required(switch) = %q; want none, any one complete key suffices", got)
		}
		sw := func(attrs ...graph.AttrValue) importer.Fragment {
			return importer.Fragment{Nodes: []importer.NodeEntry{{
				Node:  graph.Node{ID: "x", Type: "switch", Layer: graph.Physical},
				Attrs: attrs,
			}}}
		}
		for _, tc := range []struct {
			desc string
			frag importer.Fragment
		}{
			{"first key only", sw(value("serial", "S1"))},
			{"second key only", sw(value("hostname", "core1"), value("site", "fra1"))},
			{"both keys", sw(value("serial", "S2"), value("hostname", "core2"), value("site", "fra1"))},
		} {
			p, err := merge.Compute(graph.New(r), r, tc.frag)
			if err != nil {
				t.Errorf("switch with %s: %v", tc.desc, err)
				continue
			}
			g := graph.New(r)
			if err := merge.Apply(g, p); err != nil {
				t.Errorf("switch with %s: Apply: %v", tc.desc, err)
			}
		}
		for _, tc := range []struct {
			desc string
			frag importer.Fragment
		}{
			{"no identity value", sw(value("os-version", "9.3"))},
			{"each key only partly", sw(value("hostname", "core1"), value("os-version", "9.3"))},
		} {
			if _, err := merge.Compute(graph.New(r), r, tc.frag); !errors.Is(err, merge.ErrNoIdentity) {
				t.Errorf("switch with %s: got %v; want ErrNoIdentity", tc.desc, err)
			}
		}
	})
}
