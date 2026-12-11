package types_test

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

func TestEmptyValueDoesNotSatisfyRequiredAttribute(t *testing.T) {
	req.Verifies(t, "NETMAP-R79")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(`
types:
  - name: router
    kind: node
    layer: l3
    identity: [hostname]
    attributes:
      - {name: hostname, required: true}
      - {name: site, required: true}
  - name: uplink
    kind: link
    layer: l3
    identity: [circuit-id]
    attributes:
      - {name: circuit-id, required: true}
`)}})
	if err != nil {
		t.Fatal(err)
	}
	intended := func(name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Intended, Value: value, Source: "user:alice"}
	}
	observed := func(name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Observed, Value: value, Source: "collector:snmp"}
	}
	router := func(id graph.ID) graph.Node { return graph.Node{ID: id, Type: "router", Layer: graph.L3} }
	setup := func(t *testing.T) *graph.Graph {
		t.Helper()
		g := graph.New(reg)
		for _, id := range []graph.ID{"r1", "r2"} {
			if err := g.AddNode(router(id), intended("hostname", string(id)), intended("site", "fra1")); err != nil {
				t.Fatal(err)
			}
		}
		return g
	}

	t.Run("add", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			attrs []graph.AttrValue
			want  error
		}{
			{"empty intended value", []graph.AttrValue{intended("hostname", ""), intended("site", "fra1")}, graph.ErrMissingRequired},
			{"empty values in both states", []graph.AttrValue{intended("hostname", "r3"), intended("site", ""), observed("site", "")}, graph.ErrMissingRequired},
			{"empty intended, filled observed", []graph.AttrValue{intended("hostname", "r3"), intended("site", ""), observed("site", "fra1")}, nil},
		} {
			g := setup(t)
			if err := g.AddNode(router("r3"), tc.attrs...); !errors.Is(err, tc.want) {
				t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
			}
		}
		g := setup(t)
		if err := g.AddLink(graph.Link{ID: "u1", Type: "uplink", Layer: graph.L3, A: "r1", B: "r2"}, intended("circuit-id", "")); !errors.Is(err, graph.ErrMissingRequired) {
			t.Errorf("link with empty circuit-id: got %v, want ErrMissingRequired", err)
		}
	})

	t.Run("set and remove", func(t *testing.T) {
		g := setup(t)
		if err := g.SetAttr("r1", graph.Intended, "site", "", "user:alice"); !errors.Is(err, graph.ErrMissingRequired) {
			t.Errorf("emptying the only value: got %v, want ErrMissingRequired", err)
		}
		if v, _ := g.Attr("r1", graph.Intended, "site"); v.Value != "fra1" {
			t.Errorf("refused SetAttr changed the value to %q", v.Value)
		}
		if err := g.SetAttr("r1", graph.Observed, "site", "", "collector:snmp"); err != nil {
			t.Errorf("empty observed beside a filled intended value: %v", err)
		}
		if err := g.RemoveAttr("r1", "site", graph.Intended, ""); !errors.Is(err, graph.ErrMissingRequired) {
			t.Errorf("removing the value beside an empty one: got %v, want ErrMissingRequired", err)
		}
		if err := g.SetAttr("r1", graph.Intended, "site", "", "user:alice"); !errors.Is(err, graph.ErrMissingRequired) {
			t.Errorf("emptying the value beside an empty one: got %v, want ErrMissingRequired", err)
		}
	})

	t.Run("import", func(t *testing.T) {
		g := setup(t)
		for _, tc := range []struct {
			name  string
			attrs []graph.AttrValue
			want  error
		}{
			{"new element with empty site", []graph.AttrValue{observed("hostname", "r3"), observed("site", "")}, graph.ErrMissingRequired},
			{"new element with empty identity", []graph.AttrValue{observed("hostname", ""), observed("site", "fra1")}, merge.ErrNoIdentity},
			{"matched element emptied", []graph.AttrValue{intended("hostname", "r1"), intended("site", "")}, graph.ErrMissingRequired},
			{"matched element, empty beside filled", []graph.AttrValue{observed("hostname", "r1"), observed("site", "")}, nil},
		} {
			frag := importer.Fragment{Nodes: []importer.NodeEntry{{Node: router("x"), Attrs: tc.attrs}}}
			if _, err := merge.Compute(g, reg, frag); !errors.Is(err, tc.want) {
				t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
			}
		}
	})
}
