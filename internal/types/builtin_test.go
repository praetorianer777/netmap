package types

import (
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestBuiltinTypes(t *testing.T) {
	req.Verifies(t, "NETMAP-R51")

	r, err := Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	if s := r.Stray(); len(s) != 0 {
		t.Errorf("Stray() = %q; want none", s)
	}

	want := []struct {
		name  string
		kind  Kind
		layer graph.Layer
	}{
		{"router", Node, graph.Physical},
		{"switch", Node, graph.Physical},
		{"firewall", Node, graph.Physical},
		{"server", Node, graph.Physical},
		{"interface", Node, graph.Physical},
		{"fibre-span", Link, graph.Optical},
		{"optical-channel", Link, graph.Optical},
		{"ethernet-link", Link, graph.Physical},
		{"vlan", Node, graph.L2},
		{"ebpf-program", Node, graph.L2},
		{"ip-subnet", Node, graph.L3},
		{"ip-address", Node, graph.L3},
		{"vxlan-tunnel", Link, graph.Overlay},
		{"bgp-session", Link, graph.L3},
	}
	for _, w := range want {
		t.Run(w.name, func(t *testing.T) {
			lookup := r.NodeType
			if w.kind == Link {
				lookup = r.LinkType
			}
			typ, ok := lookup(w.name)
			if !ok {
				t.Fatalf("%s type %q not found", w.kind, w.name)
			}
			if typ.Layer != w.layer {
				t.Errorf("layer = %q; want %q", typ.Layer, w.layer)
			}
		})
	}

	all := append(r.NodeTypes(), r.LinkTypes()...)
	if len(all) < len(want) {
		t.Errorf("got %d built-in types; want at least %d", len(all), len(want))
	}
	for _, typ := range all {
		t.Run("identity of "+typ.Name, func(t *testing.T) {
			if len(typ.Identity) == 0 {
				t.Fatal("no identity")
			}
			attrs := map[string]Attribute{}
			for _, a := range typ.Attributes {
				attrs[a.Name] = a
				if a.Description == "" {
					t.Errorf("attribute %q has no description", a.Name)
				}
			}
			// Only the primary key must be required: a further key exists
			// for sources that know other attributes, so its attributes
			// may be missing from an element.
			for i, key := range typ.Identity {
				for _, k := range key {
					a, ok := attrs[k]
					switch {
					case !ok:
						t.Errorf("identity attribute %q is not declared", k)
					case i == 0 && !a.Required:
						t.Errorf("identity attribute %q of the first key is not required", k)
					}
				}
			}
		})
	}
}
