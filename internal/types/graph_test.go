package types

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
)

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
		if err := g.AddNode(n); err != nil {
			t.Fatalf("node %q: %v", n.ID, err)
		}
	}
	if err := g.AddLink(graph.Link{ID: "u1", Type: "uplink", Layer: graph.L3, A: "r1", B: "r2"}); err != nil {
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
		if err := g.AddNode(n); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.AddLink(graph.Link{ID: "u1", Type: "uplink", Layer: graph.L3, A: "r1", B: "r2"}); err != nil {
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
