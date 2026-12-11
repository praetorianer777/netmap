package graph

import (
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestChangeTimesNeverGoBackwards(t *testing.T) {
	req.Verifies(t, "NETMAP-R65")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t0 := t1.Add(-time.Hour)
	clock := t1
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }

	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})

	clock = t0
	mustAddLink(t, g, Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"})
	mustSetAttr(t, g, "sw1", Observed, "mtu", "1500", "collector:snmp")
	mustAddNode(t, g, Node{ID: "sw3", Layer: Physical})

	for i, c := range g.history {
		if !c.at.Equal(t1) {
			t.Errorf("change %d recorded at %v, want %v", i, c.at, t1)
		}
	}
	want := Value{"1500", "collector:snmp", t1}
	if v, _ := g.Attr("sw1", Observed, "mtu"); v != want {
		t.Errorf("value = %+v, want %+v with the time of its change", v, want)
	}

	for _, at := range []time.Time{t1, t1.Add(time.Hour)} {
		p := g.At(at)
		if got := nodeIDs(p.Nodes()); !slices.Equal(got, []ID{"sw1", "sw2", "sw3"}) {
			t.Errorf("At(%v).Nodes() = %v, want [sw1 sw2 sw3]", at, got)
		}
		if got := linkIDs(p.Links()); !slices.Equal(got, []ID{"cable1"}) {
			t.Errorf("At(%v).Links() = %v, want [cable1]", at, got)
		}
		if v, _ := p.Attr("sw1", Observed, "mtu"); v != want {
			t.Errorf("At(%v) value = %+v, want %+v", at, v, want)
		}
	}
	for _, at := range []time.Time{t0, t1.Add(-time.Nanosecond)} {
		p := g.At(at)
		if got := p.Nodes(); len(got) != 0 {
			t.Errorf("At(%v).Nodes() = %v, want none", at, nodeIDs(got))
		}
		if got := p.Links(); len(got) != 0 {
			t.Errorf("At(%v).Links() = %v, want none", at, linkIDs(got))
		}
	}

	t2 := t1.Add(time.Minute)
	clock = t2
	mustAddNode(t, g, Node{ID: "sw4", Layer: Physical})
	if got := g.history[len(g.history)-1].at; !got.Equal(t2) {
		t.Errorf("change after the clock caught up recorded at %v, want %v", got, t2)
	}
	if got := nodeIDs(g.At(t1).Nodes()); !slices.Equal(got, []ID{"sw1", "sw2", "sw3"}) {
		t.Errorf("At(t1).Nodes() = %v after a later change, want [sw1 sw2 sw3]", got)
	}
}
