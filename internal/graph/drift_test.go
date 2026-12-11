package graph

import (
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestDriftReport(t *testing.T) {
	req.Verifies(t, "NETMAP-R15")

	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	clock := t0
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }
	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
		t.Fatal(err)
	}

	set := func(id ID, state State, name, value, source string) {
		t.Helper()
		if err := g.SetAttr(id, state, name, value, source); err != nil {
			t.Fatal(err)
		}
	}

	if got := g.Drift(); len(got) != 0 {
		t.Fatalf("Drift() on a graph without attributes = %+v, want none", got)
	}

	set("sw2", Intended, "mtu", "9216", "user:alice")
	set("sw1", Intended, "mtu", "9216", "user:alice")
	set("sw1", Intended, "hostname", "sw1.fra1", "importer:netplan")
	set("sw1", Intended, "vlan", "100", "user:alice")
	set("cable1", Intended, "speed", "100G", "user:alice")
	set("sw2", Intended, "location", "fra1", "user:alice")
	clock = t1
	set("sw2", Observed, "mtu", "1500", "collector:snmp")
	set("sw1", Observed, "mtu", "1500", "collector:snmp")
	set("sw1", Observed, "hostname", "sw1-fra1", "collector:snmp")
	set("sw1", Observed, "vlan", "100", "collector:snmp")
	set("cable1", Observed, "speed", "10G", "collector:lldp")
	set("sw2", Observed, "serial", "ABC123", "collector:snmp")

	want := []Drift{
		{ID: "cable1", Name: "speed", Kind: DriftMismatch, Intended: Value{"100G", "user:alice", t0}, Observed: Value{"10G", "collector:lldp", t1}},
		{ID: "sw1", Name: "hostname", Kind: DriftMismatch, Intended: Value{"sw1.fra1", "importer:netplan", t0}, Observed: Value{"sw1-fra1", "collector:snmp", t1}},
		{ID: "sw1", Name: "mtu", Kind: DriftMismatch, Intended: Value{"9216", "user:alice", t0}, Observed: Value{"1500", "collector:snmp", t1}},
		{ID: "sw2", Name: "mtu", Kind: DriftMismatch, Intended: Value{"9216", "user:alice", t0}, Observed: Value{"1500", "collector:snmp", t1}},
	}

	for _, tc := range []struct {
		name string
		mod  func()
		want []Drift
	}{
		{
			name: "differing values on nodes and links are listed as mismatches with both sides, equal ones are not",
			want: want,
		},
		{
			name: "order is stable across calls",
			want: want,
		},
		{
			name: "an attribute stops drifting once its observed value matches",
			mod:  func() { set("sw2", Observed, "mtu", "9216", "collector:snmp") },
			want: want[:3],
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mod != nil {
				tc.mod()
			}
			got := slices.DeleteFunc(g.Drift(), func(d Drift) bool { return d.Kind != DriftMismatch })
			if !slices.Equal(got, tc.want) {
				t.Errorf("Drift() =\n%+v\nwant\n%+v", got, tc.want)
			}
		})
	}
}
