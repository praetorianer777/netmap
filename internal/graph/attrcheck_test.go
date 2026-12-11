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

const checkedTypes = `
types:
  - name: switch
    kind: node
    layer: physical
    identity: [hostname]
    attributes:
      - {name: hostname}
      - {name: mtu, type: integer}
      - {name: poe, type: boolean}
      - {name: mgmt-ip, type: ip-address}
      - {name: mgmt-net, type: ip-prefix}
      - {name: base-mac, type: mac-address}
      - {name: description}
  - name: cable
    kind: link
    layer: physical
    identity: [label]
    attributes:
      - {name: label, type: string}
      - {name: length-m, type: integer}
      - {name: note, type: string}
`

func TestAttributeCheckedAgainstType(t *testing.T) {
	req.Verifies(t, "NETMAP-R47")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(checkedTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	setup := func(t *testing.T) *graph.Graph {
		t.Helper()
		g := graph.New(reg)
		for _, n := range []graph.Node{
			{ID: "sw1", Type: "switch", Layer: graph.Physical},
			{ID: "sw2", Type: "switch", Layer: graph.Physical},
		} {
			if err := g.AddNode(n, graph.AttrValue{Name: "hostname", State: graph.Intended, Value: string(n.ID), Source: "importer:netplan"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.AddLink(graph.Link{ID: "c1", Type: "cable", Layer: graph.Physical, A: "sw1", B: "sw2"},
			graph.AttrValue{Name: "label", State: graph.Intended, Value: "c1", Source: "importer:netplan"}); err != nil {
			t.Fatal(err)
		}
		return g
	}
	states := []graph.State{graph.Intended, graph.Observed}

	for _, tc := range []struct {
		id           graph.ID
		name         string
		valid, wrong string
	}{
		{"sw1", "mtu", "9216", "12a"},
		{"sw1", "poe", "true", "yes"},
		{"sw1", "mgmt-ip", "10.0.0.30", "10.0.0.300"},
		{"sw1", "mgmt-net", "10.0.0.0/24", "10.0.0.0/33"},
		{"sw1", "base-mac", "00:1a:2b:3c:4d:5e", "zz:1a:2b:3c:4d:5e"},
		{"c1", "length-m", "-3", "3.5"},
	} {
		for _, state := range states {
			t.Run(tc.name+" "+string(state), func(t *testing.T) {
				g := setup(t)
				if err := g.SetAttr(tc.id, state, tc.name, tc.valid, "user:alice"); err != nil {
					t.Fatalf("valid value %q: %v", tc.valid, err)
				}
				err := g.SetAttr(tc.id, state, tc.name, tc.wrong, "collector:snmp")
				if !errors.Is(err, graph.ErrInvalidValue) {
					t.Fatalf("value %q: got %v, want graph.ErrInvalidValue", tc.wrong, err)
				}
				if !errors.Is(err, types.ErrInvalidValue) {
					t.Errorf("value %q: got %v, want it to wrap types.ErrInvalidValue", tc.wrong, err)
				}
				for _, gr := range []*graph.Graph{g, g.At(time.Now().Add(time.Hour))} {
					if v, _ := gr.Attr(tc.id, state, tc.name); v.Value != tc.valid || v.Source != "user:alice" {
						t.Errorf("after rejection: got %+v, want the earlier valid value", v)
					}
				}
			})
		}
	}

	t.Run("string accepts any value", func(t *testing.T) {
		g := setup(t)
		for _, v := range []string{"", "sw1.fra1", "10.0.0.300", "äöü / \t"} {
			for _, state := range states {
				if err := g.SetAttr("sw1", state, "description", v, "user:alice"); err != nil {
					t.Errorf("%s description %q: %v", state, v, err)
				}
				if err := g.SetAttr("c1", state, "note", v, "user:alice"); err != nil {
					t.Errorf("%s note %q: %v", state, v, err)
				}
			}
		}
	})

	t.Run("empty value of a required string is refused", func(t *testing.T) {
		g := setup(t)
		for _, a := range []struct {
			id   graph.ID
			name string
		}{{"sw1", "hostname"}, {"c1", "label"}} {
			if err := g.SetAttr(a.id, graph.Intended, a.name, "", "user:alice"); !errors.Is(err, graph.ErrMissingRequired) {
				t.Errorf("empty %s: got %v, want ErrMissingRequired", a.name, err)
			}
		}
	})

	for _, tc := range []struct {
		desc string
		id   graph.ID
		name string
	}{
		{"misspelled name", "sw1", "hostnme"},
		{"name in another case", "sw1", "MTU"},
		{"link attribute on a node", "sw1", "length-m"},
		{"node attribute on a link", "c1", "mtu"},
		{"empty name", "sw1", ""},
	} {
		for _, state := range states {
			t.Run(tc.desc+" "+string(state), func(t *testing.T) {
				g := setup(t)
				if err := g.SetAttr(tc.id, state, tc.name, "1", "user:alice"); !errors.Is(err, graph.ErrUndeclaredAttribute) {
					t.Fatalf("got %v, want ErrUndeclaredAttribute", err)
				}
				for _, gr := range []*graph.Graph{g, g.At(time.Now().Add(time.Hour))} {
					if v, ok := gr.Attr(tc.id, state, tc.name); ok {
						t.Errorf("rejected attribute stored: %+v", v)
					}
				}
			})
		}
	}

	t.Run("past graph keeps the checks", func(t *testing.T) {
		g := setup(t)
		if err := g.SetAttr("sw1", graph.Intended, "mtu", "9216", "user:alice"); err != nil {
			t.Fatal(err)
		}
		past := g.At(time.Now().Add(time.Hour))
		if err := past.SetAttr("sw1", graph.Observed, "mtu", "12a", "collector:snmp"); !errors.Is(err, graph.ErrInvalidValue) {
			t.Errorf("invalid value in past graph: got %v, want ErrInvalidValue", err)
		}
		if err := past.SetAttr("sw1", graph.Observed, "speed", "1", "collector:snmp"); !errors.Is(err, graph.ErrUndeclaredAttribute) {
			t.Errorf("undeclared attribute in past graph: got %v, want ErrUndeclaredAttribute", err)
		}
		if err := past.SetAttr("sw1", graph.Observed, "mtu", "1500", "collector:snmp"); err != nil {
			t.Errorf("valid value in past graph: %v", err)
		}
	})
}
