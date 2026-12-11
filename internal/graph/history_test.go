package graph

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestGraphAtPastTime(t *testing.T) {
	req.Verifies(t, "NETMAP-R16")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t2 := t1.Add(24 * time.Hour)
	t3 := t2.Add(24 * time.Hour)
	clock := t1
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }

	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
	mustAddLink(t, g, Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"})
	mustAddLink(t, g, Link{ID: "tunnel", Layer: Overlay, A: "sw1", B: "sw2"})
	if err := g.AddNode(Node{ID: "sw1", Layer: L3}); !errors.Is(err, ErrDuplicateID) {
		t.Fatalf("duplicate node: got %v, want ErrDuplicateID", err)
	}

	clock = t2
	mustRide(t, g, "tunnel", "cable1")
	mustRide(t, g, "tunnel", "cable1")
	mustSetAttr(t, g, "sw1", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw1", Observed, "mtu", "9216", "collector:snmp")

	clock = t3
	mustSetAttr(t, g, "sw1", Observed, "mtu", "1500", "collector:snmp")
	mustAddLink(t, g, Link{ID: "backup", Layer: Physical, A: "sw1", B: "sw2"})
	if err := g.AddRidesOver("cable1", "tunnel", "user:test"); !errors.Is(err, ErrCycle) {
		t.Fatalf("cyclic rides-over: got %v, want ErrCycle", err)
	}
	if err := g.SetAttr("sw2", Observed, "mtu", "1500", ""); !errors.Is(err, ErrNoSource) {
		t.Fatalf("value without source: got %v, want ErrNoSource", err)
	}

	if got, want := len(g.history), 9; got != want {
		t.Fatalf("history holds %d changes, want %d accepted ones", got, want)
	}

	intendedMTU := Value{"9216", "user:alice", t2}
	observedMTU := Value{"9216", "collector:snmp", t2}
	changedMTU := Value{"1500", "collector:snmp", t3}

	for _, tc := range []struct {
		name          string
		at            time.Time
		nodes, links  []ID
		ridesOver     []ID
		carries       []ID
		intended      *Value
		observed      *Value
		impactSw1     []ID
		impactCable1  []ID
		driftObserved *Value
	}{
		{
			name: "before the first change the graph is empty",
			at:   t1.Add(-time.Second),
		},
		{
			name:      "at the time of the first changes they are included",
			at:        t1,
			nodes:     []ID{"sw1", "sw2"},
			links:     []ID{"cable1", "tunnel"},
			impactSw1: []ID{"cable1", "tunnel"},
		},
		{
			name:         "between two changes the earlier state holds",
			at:           t2.Add(time.Hour),
			nodes:        []ID{"sw1", "sw2"},
			links:        []ID{"cable1", "tunnel"},
			ridesOver:    []ID{"cable1"},
			carries:      []ID{"tunnel"},
			intended:     &intendedMTU,
			observed:     &observedMTU,
			impactSw1:    []ID{"cable1", "tunnel"},
			impactCable1: []ID{"tunnel"},
		},
		{
			name:          "at the latest change the value that replaced an older one is current",
			at:            t3,
			nodes:         []ID{"sw1", "sw2"},
			links:         []ID{"backup", "cable1", "tunnel"},
			ridesOver:     []ID{"cable1"},
			carries:       []ID{"tunnel"},
			intended:      &intendedMTU,
			observed:      &changedMTU,
			impactSw1:     []ID{"backup", "cable1", "tunnel"},
			impactCable1:  []ID{"tunnel"},
			driftObserved: &changedMTU,
		},
		{
			name:          "after the latest change the current state is returned",
			at:            t3.Add(7 * 24 * time.Hour),
			nodes:         []ID{"sw1", "sw2"},
			links:         []ID{"backup", "cable1", "tunnel"},
			ridesOver:     []ID{"cable1"},
			carries:       []ID{"tunnel"},
			intended:      &intendedMTU,
			observed:      &changedMTU,
			impactSw1:     []ID{"backup", "cable1", "tunnel"},
			impactCable1:  []ID{"tunnel"},
			driftObserved: &changedMTU,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := g.At(tc.at)
			if got := nodeIDs(p.Nodes()); !slices.Equal(got, tc.nodes) {
				t.Errorf("Nodes() = %v, want %v", got, tc.nodes)
			}
			if got := linkIDs(p.Links()); !slices.Equal(got, tc.links) {
				t.Errorf("Links() = %v, want %v", got, tc.links)
			}
			if n, ok := p.Node("sw1"); ok && n.Layer != Physical {
				t.Errorf("sw1 has layer %q from a rejected change, want %q", n.Layer, Physical)
			}
			if got := p.RidesOver("tunnel"); !slices.Equal(got, tc.ridesOver) {
				t.Errorf("RidesOver(tunnel) = %v, want %v", got, tc.ridesOver)
			}
			if got := p.Carries("cable1"); !slices.Equal(got, tc.carries) {
				t.Errorf("Carries(cable1) = %v, want %v", got, tc.carries)
			}
			checkAttr(t, p, Intended, tc.intended)
			checkAttr(t, p, Observed, tc.observed)
			if _, ok := p.Attr("sw2", Observed, "mtu"); ok {
				t.Error("rejected value of sw2 is present")
			}
			if got := p.Impact("sw1"); !slices.Equal(got, tc.impactSw1) {
				t.Errorf("Impact(sw1) = %v, want %v", got, tc.impactSw1)
			}
			if got := p.Impact("cable1"); !slices.Equal(got, tc.impactCable1) {
				t.Errorf("Impact(cable1) = %v, want %v", got, tc.impactCable1)
			}
			var want []Drift
			if tc.driftObserved != nil {
				want = []Drift{{ID: "sw1", Name: "mtu", Kind: DriftMismatch, Intended: intendedMTU, Observed: *tc.driftObserved}}
			}
			if got := p.Drift(); !slices.Equal(got, want) {
				t.Errorf("Drift() = %+v, want %+v", got, want)
			}
		})
	}

	t.Run("the past graph and the graph do not share state", func(t *testing.T) {
		p := g.At(t2)
		clock = t3.Add(time.Hour)
		mustAddNode(t, p, Node{ID: "sw3", Layer: Physical})
		mustSetAttr(t, p, "sw1", Intended, "mtu", "1500", "user:bob")
		mustRide(t, p, "sw3", "tunnel")
		if _, ok := g.Node("sw3"); ok {
			t.Error("node added to the past graph appears in the graph")
		}
		if v, _ := g.Attr("sw1", Intended, "mtu"); v != intendedMTU {
			t.Errorf("graph value = %+v after changing the past graph, want %+v", v, intendedMTU)
		}
		if got := g.Carries("tunnel"); len(got) != 0 {
			t.Errorf("Carries(tunnel) = %v after changing the past graph, want none", got)
		}

		mustSetAttr(t, g, "sw1", Observed, "mtu", "9000", "collector:snmp")
		mustAddNode(t, g, Node{ID: "sw4", Layer: Physical})
		if v, _ := p.Attr("sw1", Observed, "mtu"); v != observedMTU {
			t.Errorf("past value = %+v after changing the graph, want %+v", v, observedMTU)
		}
		if _, ok := p.Node("sw4"); ok {
			t.Error("node added to the graph appears in the past graph")
		}
		if got := nodeIDs(p.At(t1).Nodes()); !slices.Equal(got, []ID{"sw1", "sw2"}) {
			t.Errorf("past graph At(t1).Nodes() = %v, want [sw1 sw2]", got)
		}
	})
}

func checkAttr(t *testing.T, g *Graph, state State, want *Value) {
	t.Helper()
	got, ok := g.Attr("sw1", state, "mtu")
	switch {
	case want == nil && ok:
		t.Errorf("Attr(sw1, %s, mtu) = %+v, want none", state, got)
	case want != nil && (!ok || got != *want):
		t.Errorf("Attr(sw1, %s, mtu) = %+v, %v, want %+v", state, got, ok, *want)
	}
}

func nodeIDs(ns []Node) []ID {
	var ids []ID
	for _, n := range ns {
		ids = append(ids, n.ID)
	}
	return ids
}

func linkIDs(ls []Link) []ID {
	var ids []ID
	for _, l := range ls {
		ids = append(ids, l.ID)
	}
	return ids
}

func mustAddLink(t *testing.T, g *Graph, l Link) {
	t.Helper()
	if err := g.AddLink(l); err != nil {
		t.Fatal(err)
	}
}

func mustSetAttr(t *testing.T, g *Graph, id ID, state State, name, value, source string) {
	t.Helper()
	if err := g.SetAttr(id, state, name, value, source); err != nil {
		t.Fatal(err)
	}
}
