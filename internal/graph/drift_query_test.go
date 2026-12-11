package graph

import (
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestDriftNarrowed(t *testing.T) {
	req.Verifies(t, "NETMAP-R61")

	g := New(anyTypes{})
	mustAddNode(t, g, Node{ID: "sw1", Layer: L2})
	mustAddNode(t, g, Node{ID: "sw2", Layer: L2})
	mustAddNode(t, g, Node{ID: "r1", Layer: L3})
	mustAddNode(t, g, Node{ID: "olt1", Layer: Optical})
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
		t.Fatal(err)
	}
	drift := func(id ID, name, intended, observed string) {
		t.Helper()
		for state, v := range map[State]string{Intended: intended, Observed: observed} {
			if err := g.SetAttr(id, state, name, v, "test"); err != nil {
				t.Fatal(err)
			}
		}
	}
	drift("sw1", "mtu", "9216", "1500")
	drift("sw1", "vlan", "100", "200")
	drift("sw2", "mtu", "9216", "1500")
	drift("sw2", "hostname", "sw2", "sw2")
	drift("r1", "mtu", "9000", "1500")
	drift("r1", "hostname", "r1.fra1", "r1-fra1")
	drift("olt1", "mtu", "2000", "1600")
	drift("cable1", "speed", "100G", "10G")

	type key struct {
		id   ID
		name string
	}
	all := []key{
		{"cable1", "speed"},
		{"olt1", "mtu"},
		{"r1", "hostname"},
		{"r1", "mtu"},
		{"sw1", "mtu"},
		{"sw1", "vlan"},
		{"sw2", "mtu"},
	}

	for _, tc := range []struct {
		name string
		q    DriftQuery
		want []key
	}{
		{"an empty query lists all drift", DriftQuery{}, all},
		{"one element", DriftQuery{Elements: []ID{"sw1"}}, []key{{"sw1", "mtu"}, {"sw1", "vlan"}}},
		{"a link", DriftQuery{Elements: []ID{"cable1"}}, []key{{"cable1", "speed"}}},
		{"several elements", DriftQuery{Elements: []ID{"r1", "cable1"}}, []key{{"cable1", "speed"}, {"r1", "hostname"}, {"r1", "mtu"}}},
		{"an element with drifting and matching values", DriftQuery{Elements: []ID{"sw2"}}, []key{{"sw2", "mtu"}}},
		{"an unknown element", DriftQuery{Elements: []ID{"nope"}}, nil},
		{"one layer", DriftQuery{Layers: []Layer{L2}}, []key{{"sw1", "mtu"}, {"sw1", "vlan"}, {"sw2", "mtu"}}},
		{"several layers", DriftQuery{Layers: []Layer{Physical, Optical}}, []key{{"cable1", "speed"}, {"olt1", "mtu"}}},
		{"a layer without elements", DriftQuery{Layers: []Layer{Cloud}}, nil},
		{"one attribute", DriftQuery{Attrs: []string{"mtu"}}, []key{{"olt1", "mtu"}, {"r1", "mtu"}, {"sw1", "mtu"}, {"sw2", "mtu"}}},
		{"several attributes", DriftQuery{Attrs: []string{"speed", "vlan"}}, []key{{"cable1", "speed"}, {"sw1", "vlan"}}},
		{"an attribute that matches on some elements", DriftQuery{Attrs: []string{"hostname"}}, []key{{"r1", "hostname"}}},
		{"an unknown attribute", DriftQuery{Attrs: []string{"nope"}}, nil},
		{
			"layers and an attribute: MTU drift on l2 or l3",
			DriftQuery{Layers: []Layer{L2, L3}, Attrs: []string{"mtu"}},
			[]key{{"r1", "mtu"}, {"sw1", "mtu"}, {"sw2", "mtu"}},
		},
		{"an element and an attribute", DriftQuery{Elements: []ID{"sw1"}, Attrs: []string{"vlan"}}, []key{{"sw1", "vlan"}}},
		{"an element and a layer it is not on", DriftQuery{Elements: []ID{"sw1"}, Layers: []Layer{L3}}, nil},
		{
			"all three kinds",
			DriftQuery{Elements: []ID{"sw1", "r1", "cable1"}, Layers: []Layer{L2, Physical}, Attrs: []string{"mtu", "speed"}},
			[]key{{"cable1", "speed"}, {"sw1", "mtu"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []key
			for _, d := range g.DriftOf(tc.q) {
				got = append(got, key{d.ID, d.Name})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("DriftOf(%+v) = %v, want %v", tc.q, got, tc.want)
			}
		})
	}

	if got, want := g.DriftOf(DriftQuery{}), g.Drift(); !slices.Equal(got, want) {
		t.Errorf("DriftOf(DriftQuery{}) = %+v, want Drift() = %+v", got, want)
	}
}
