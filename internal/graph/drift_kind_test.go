package graph

import (
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestDriftListsIntendedValuesNeverObserved(t *testing.T) {
	req.Verifies(t, "NETMAP-R58")

	t0 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	g := New(anyTypes{})
	g.now = func() time.Time { return t0 }
	mustAddNode(t, g, Node{ID: "sw1", Layer: L2})
	mustAddNode(t, g, Node{ID: "sw2", Layer: L2})
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
		t.Fatal(err)
	}
	mustSetAttr(t, g, "sw1", Intended, "vlan", "100", "user:alice")
	mustSetAttr(t, g, "sw1", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw1", Observed, "mtu", "9216", "collector:snmp")
	mustSetAttr(t, g, "sw2", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw2", Observed, "mtu", "1500", "collector:snmp")
	mustSetAttr(t, g, "cable1", Intended, "speed", "100G", "user:alice")

	neverObserved := func(id ID, name, value string) Drift {
		return Drift{ID: id, Name: name, Kind: DriftNeverObserved, Intended: Value{value, "user:alice", t0}}
	}
	want := []Drift{
		neverObserved("cable1", "speed", "100G"),
		neverObserved("sw1", "vlan", "100"),
		{ID: "sw2", Name: "mtu", Kind: DriftMismatch, Intended: Value{"9216", "user:alice", t0}, Observed: Value{"1500", "collector:snmp", t0}},
	}
	if got := g.Drift(); !slices.Equal(got, want) {
		t.Errorf("Drift() =\n%+v\nwant intended values never observed beside the mismatch\n%+v", got, want)
	}
	if got, want := g.DriftOf(DriftQuery{Layers: []Layer{Physical}}), want[:1]; !slices.Equal(got, want) {
		t.Errorf("DriftOf(physical) = %+v, want %+v", got, want)
	}

	mustSetAttr(t, g, "sw1", Observed, "vlan", "100", "collector:snmp")
	if got := g.DriftOf(DriftQuery{Elements: []ID{"sw1"}}); len(got) != 0 {
		t.Errorf("Drift() of sw1 once its VLAN is observed as intended = %+v, want none", got)
	}
}

func TestDriftListsObservedValuesNeverIntended(t *testing.T) {
	req.Verifies(t, "NETMAP-R59")

	t0 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	g := New(anyTypes{})
	g.now = func() time.Time { return t0 }
	mustAddNode(t, g, Node{ID: "sw1", Layer: L2})
	mustAddNode(t, g, Node{ID: "sw2", Layer: L2})
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
		t.Fatal(err)
	}
	mustSetAttr(t, g, "sw1", Observed, "vlan", "666", "collector:snmp")
	mustSetAttr(t, g, "sw1", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw1", Observed, "mtu", "9216", "collector:snmp")
	mustSetAttr(t, g, "sw2", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw2", Observed, "mtu", "1500", "collector:snmp")
	mustSetAttr(t, g, "cable1", Observed, "speed", "10G", "collector:lldp")

	want := []Drift{
		{ID: "cable1", Name: "speed", Kind: DriftNeverIntended, Observed: Value{"10G", "collector:lldp", t0}},
		{ID: "sw1", Name: "vlan", Kind: DriftNeverIntended, Observed: Value{"666", "collector:snmp", t0}},
		{ID: "sw2", Name: "mtu", Kind: DriftMismatch, Intended: Value{"9216", "user:alice", t0}, Observed: Value{"1500", "collector:snmp", t0}},
	}
	if got := g.Drift(); !slices.Equal(got, want) {
		t.Errorf("Drift() =\n%+v\nwant observed values never intended beside the mismatch\n%+v", got, want)
	}
	if got, want := g.DriftOf(DriftQuery{Attrs: []string{"vlan"}}), want[1:2]; !slices.Equal(got, want) {
		t.Errorf("DriftOf(vlan) = %+v, want %+v", got, want)
	}

	mustSetAttr(t, g, "sw1", Intended, "vlan", "666", "user:alice")
	if got := g.DriftOf(DriftQuery{Elements: []ID{"sw1"}}); len(got) != 0 {
		t.Errorf("Drift() of sw1 once its VLAN is intended as observed = %+v, want none", got)
	}
}

func TestDriftMarksObservationsOlderThanIntent(t *testing.T) {
	req.Verifies(t, "NETMAP-R60")

	t0 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	t1, t2, t3 := t0.Add(time.Hour), t0.Add(2*time.Hour), t0.Add(3*time.Hour)
	clock := t0
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }
	mustAddNode(t, g, Node{ID: "sw1", Layer: L2})
	mustAddNode(t, g, Node{ID: "sw2", Layer: L2})

	mustSetAttr(t, g, "sw1", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw2", Intended, "mtu", "9216", "user:alice")
	mustSetAttr(t, g, "sw2", Intended, "vlan", "100", "user:alice")
	clock = t1
	mustSetAttr(t, g, "sw1", Observed, "mtu", "1500", "collector:snmp")
	mustSetAttr(t, g, "sw2", Observed, "mtu", "1500", "collector:snmp")
	mustSetAttr(t, g, "sw2", Observed, "vlan", "100", "collector:snmp")
	mustSetAttr(t, g, "sw2", Observed, "serial", "ABC123", "collector:snmp")
	clock = t2
	mustSetAttr(t, g, "sw1", Intended, "mtu", "1600", "user:alice")
	mustSetAttr(t, g, "sw2", Intended, "vlan", "200", "user:alice")
	mustSetAttr(t, g, "sw2", Intended, "hostname", "sw2", "user:alice")

	type mark struct {
		id             ID
		name           string
		notYetObserved bool
	}
	marks := func() []mark {
		var out []mark
		for _, d := range g.Drift() {
			out = append(out, mark{d.ID, d.Name, d.NotYetObserved})
		}
		return out
	}

	want := []mark{
		{"sw1", "mtu", true},
		{"sw2", "hostname", false},
		{"sw2", "mtu", false},
		{"sw2", "serial", false},
		{"sw2", "vlan", true},
	}
	if got := marks(); !slices.Equal(got, want) {
		t.Errorf("after intent changed past the observations: Drift() marks = %v, want %v", got, want)
	}

	clock = t3
	mustSetAttr(t, g, "sw1", Observed, "mtu", "1500", "collector:snmp")
	mustSetAttr(t, g, "sw2", Observed, "vlan", "100", "collector:snmp")
	want[0].notYetObserved, want[4].notYetObserved = false, false
	if got := marks(); !slices.Equal(got, want) {
		t.Errorf("after observing again: Drift() marks = %v, want %v", got, want)
	}

	mustSetAttr(t, g, "sw1", Intended, "mtu", "1600", "user:bob")
	if d := g.DriftOf(DriftQuery{Elements: []ID{"sw1"}}); len(d) != 1 || d[0].NotYetObserved {
		t.Errorf("intent and observation stored at the same time: DriftOf(sw1) = %+v, want one drift not marked", d)
	}
}
