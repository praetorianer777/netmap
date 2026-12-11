package types

import (
	"errors"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
)

func identity(name, value string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Intended, Value: value, Source: "user:alice"}
}

func TestRegistryRestrictsGraph(t *testing.T) {
	r, err := Load(fstest.MapFS{"x.yaml": {Data: []byte("types:" + nodeRouter + linkUplink)}})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(r)
	for _, n := range []graph.Node{
		{ID: "r1", Type: "router", Layer: graph.L3},
		{ID: "r2", Type: "router", Layer: graph.L3},
	} {
		if err := g.AddNode(n, identity("hostname", string(n.ID))); err != nil {
			t.Fatalf("node %q: %v", n.ID, err)
		}
	}
	if err := g.AddLink(graph.Link{ID: "u1", Type: "uplink", Layer: graph.L3, A: "r1", B: "r2"}, identity("circuit-id", "c1")); err != nil {
		t.Fatalf("link of a defined type: %v", err)
	}
	if err := g.AddNode(graph.Node{ID: "f1", Type: "firewall", Layer: graph.L3}); !errors.Is(err, graph.ErrUndefinedType) {
		t.Errorf("node of an undefined type: got %v, want ErrUndefinedType", err)
	}
	if err := g.AddNode(graph.Node{ID: "u2", Type: "uplink", Layer: graph.L3}); !errors.Is(err, graph.ErrUndefinedType) {
		t.Errorf("node with a link type's name: got %v, want ErrUndefinedType", err)
	}
	if err := g.AddLink(graph.Link{ID: "u3", Type: "router", Layer: graph.L3, A: "r1", B: "r2"}); !errors.Is(err, graph.ErrUndefinedType) {
		t.Errorf("link with a node type's name: got %v, want ErrUndefinedType", err)
	}
}

func TestRegistryChecksAttributes(t *testing.T) {
	r, err := Load(fstest.MapFS{"x.yaml": {Data: []byte(`
types:
  - name: router
    kind: node
    layer: l3
    identity: [hostname]
    attributes: [{name: hostname}, {name: loopback, type: ip-address}]
  - name: uplink
    kind: link
    layer: l3
    identity: [circuit-id]
    attributes: [{name: circuit-id}, {name: vlan, type: integer}]
`)}})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		typeName, attr, valid, wrong string
	}{
		{"router", "loopback", "192.0.2.1", "192.0.2.256"},
		{"uplink", "vlan", "100", "ten"},
	} {
		check, ok := r.AttrCheck(tc.typeName, tc.attr)
		if !ok {
			t.Fatalf("%s.%s: not declared", tc.typeName, tc.attr)
		}
		if err := check(tc.valid); err != nil {
			t.Errorf("%s.%s = %q: %v", tc.typeName, tc.attr, tc.valid, err)
		}
		if err := check(tc.wrong); !errors.Is(err, ErrInvalidValue) {
			t.Errorf("%s.%s = %q: got %v, want ErrInvalidValue", tc.typeName, tc.attr, tc.wrong, err)
		}
	}
	for _, tc := range []struct{ typeName, attr string }{
		{"router", "vlan"},
		{"uplink", "loopback"},
		{"router", "Hostname"},
		{"firewall", "hostname"},
		{"", "hostname"},
	} {
		if _, ok := r.AttrCheck(tc.typeName, tc.attr); ok {
			t.Errorf("%q.%q: declared, want undeclared", tc.typeName, tc.attr)
		}
	}

	g := graph.New(r)
	for _, n := range []graph.Node{
		{ID: "r1", Type: "router", Layer: graph.L3},
		{ID: "r2", Type: "router", Layer: graph.L3},
	} {
		if err := g.AddNode(n, identity("hostname", string(n.ID))); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.AddLink(graph.Link{ID: "u1", Type: "uplink", Layer: graph.L3, A: "r1", B: "r2"}, identity("circuit-id", "c1")); err != nil {
		t.Fatal(err)
	}
	if err := g.SetAttr("r1", graph.Intended, "loopback", "192.0.2.1", "user:alice"); err != nil {
		t.Errorf("valid node attribute: %v", err)
	}
	if err := g.SetAttr("u1", graph.Observed, "vlan", "100", "collector:snmp"); err != nil {
		t.Errorf("valid link attribute: %v", err)
	}
	if err := g.SetAttr("r1", graph.Observed, "loopback", "192.0.2.256", "collector:snmp"); !errors.Is(err, graph.ErrInvalidValue) || !errors.Is(err, ErrInvalidValue) {
		t.Errorf("invalid node attribute: got %v, want graph.ErrInvalidValue wrapping ErrInvalidValue", err)
	}
	if err := g.SetAttr("u1", graph.Intended, "loopback", "192.0.2.1", "user:alice"); !errors.Is(err, graph.ErrUndeclaredAttribute) {
		t.Errorf("node attribute on a link: got %v, want ErrUndeclaredAttribute", err)
	}
}

func TestRegistryRequired(t *testing.T) {
	r, err := Load(fstest.MapFS{"x.yaml": {Data: []byte(`
types:
  - name: router
    kind: node
    layer: l3
    identity: [hostname]
    attributes:
      - {name: vendor}
      - {name: hostname, required: true}
      - {name: asn, type: integer, required: true}
  - name: uplink
    kind: link
    layer: l3
    identity: [circuit-id]
    attributes: [{name: circuit-id, required: true}, {name: vlan, type: integer}]
  - name: patch
    kind: link
    layer: l3
    identity: [[label], [port]]
    attributes: [{name: label}, {name: port}]
`)}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		typeName string
		want     []string
	}{
		{"router", []string{"hostname", "asn"}},
		{"uplink", []string{"circuit-id"}},
		{"patch", nil},
		{"firewall", nil},
		{"", nil},
	} {
		if got := r.Required(tc.typeName); !slices.Equal(got, tc.want) {
			t.Errorf("Required(%q) = %q, want %q", tc.typeName, got, tc.want)
		}
	}

	g := graph.New(r)
	if err := g.AddNode(graph.Node{ID: "r1", Type: "router", Layer: graph.L3},
		graph.AttrValue{Name: "hostname", State: graph.Intended, Value: "r1", Source: "user:alice"}); !errors.Is(err, graph.ErrMissingRequired) {
		t.Errorf("router without asn: got %v, want ErrMissingRequired", err)
	}
	for _, id := range []graph.ID{"r1", "r2"} {
		if err := g.AddNode(graph.Node{ID: id, Type: "router", Layer: graph.L3},
			graph.AttrValue{Name: "hostname", State: graph.Intended, Value: string(id), Source: "user:alice"},
			graph.AttrValue{Name: "asn", State: graph.Observed, Value: "65000", Source: "collector:snmp"}); err != nil {
			t.Fatalf("router %q: %v", id, err)
		}
	}
	if err := g.AddLink(graph.Link{ID: "u1", Type: "uplink", Layer: graph.L3, A: "r1", B: "r2"}); !errors.Is(err, graph.ErrMissingRequired) {
		t.Errorf("uplink without circuit-id: got %v, want ErrMissingRequired", err)
	}
	if err := g.AddLink(graph.Link{ID: "p1", Type: "patch", Layer: graph.L3, A: "r1", B: "r2"}); err != nil {
		t.Errorf("link of a type without required attributes: %v", err)
	}
}
