package graph

import (
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestChangesBetween(t *testing.T) {
	req.Verifies(t, "NETMAP-R64")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t2.Add(time.Hour)
	t4 := t3.Add(time.Hour)
	t5 := t4.Add(time.Hour)
	clock := t1
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }

	if err := g.AddNode(Node{ID: "sw1", Layer: Physical, Source: "importer:netplan"},
		AttrValue{"mtu", Observed, "1500", "importer:netplan"},
		AttrValue{"hostname", Intended, "sw1", "importer:netplan"},
	); err != nil {
		t.Fatal(err)
	}
	if err := g.AddNode(Node{ID: "sw2", Layer: Physical, Source: "collector:snmp"},
		AttrValue{"hostname", Intended, "sw2", "user:alice"},
		AttrValue{"hostname", Observed, "sw2", "collector:snmp"},
	); err != nil {
		t.Fatal(err)
	}
	mustAddLocation(t, g, Location{ID: "eu", Level: Region, Source: "user:alice"})
	mustAddLocation(t, g, Location{ID: "fra1", Level: Site, Parent: "eu", Source: "user:alice"})
	mustAddLocation(t, g, Location{ID: "ber1", Level: Site, Parent: "eu", Source: "user:alice"})

	clock = t2
	mustAddLink(t, g, Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2", Source: "collector:lldp"})
	mustAddLink(t, g, Link{ID: "tunnel", Layer: Overlay, A: "sw1", B: "sw2"})
	mustPlace(t, g, "sw1", "fra1")

	clock = t3
	mustRide(t, g, "tunnel", "cable1")
	mustSetAttr(t, g, "sw1", Intended, "mtu", "9216", "user:alice")

	clock = t4
	mustSetAttr(t, g, "sw1", Observed, "mtu", "9000", "collector:snmp")
	mustSetAttr(t, g, "sw1", Observed, "mtu", "9216", "collector:snmp")
	mustPlace(t, g, "sw1", "ber1")

	atT1 := []Change{
		{Kind: Added, Subject: SubjectNode, At: t1, Source: "importer:netplan", ID: "sw1"},
		{Kind: Added, Subject: SubjectValue, At: t1, Source: "importer:netplan", ID: "sw1", Name: "hostname", State: Intended, New: "sw1"},
		{Kind: Added, Subject: SubjectValue, At: t1, Source: "importer:netplan", ID: "sw1", Name: "mtu", State: Observed, New: "1500"},
		{Kind: Added, Subject: SubjectNode, At: t1, Source: "collector:snmp", ID: "sw2"},
		{Kind: Added, Subject: SubjectValue, At: t1, Source: "user:alice", ID: "sw2", Name: "hostname", State: Intended, New: "sw2"},
		{Kind: Added, Subject: SubjectValue, At: t1, Source: "collector:snmp", ID: "sw2", Name: "hostname", State: Observed, New: "sw2"},
		{Kind: Added, Subject: SubjectLocation, At: t1, Source: "user:alice", ID: "eu"},
		{Kind: Added, Subject: SubjectLocation, At: t1, Source: "user:alice", ID: "fra1"},
		{Kind: Added, Subject: SubjectLocation, At: t1, Source: "user:alice", ID: "ber1"},
	}
	atT2 := []Change{
		{Kind: Added, Subject: SubjectLink, At: t2, Source: "collector:lldp", ID: "cable1"},
		{Kind: Added, Subject: SubjectLink, At: t2, Source: UnknownSource, ID: "tunnel"},
		{Kind: Added, Subject: SubjectPlacement, At: t2, Source: "user:test", ID: "sw1", New: "fra1"},
	}
	atT3 := []Change{
		{Kind: Added, Subject: SubjectRidesOver, At: t3, Source: "user:test", ID: "tunnel", Lower: "cable1"},
		{Kind: Added, Subject: SubjectValue, At: t3, Source: "user:alice", ID: "sw1", Name: "mtu", State: Intended, New: "9216"},
	}
	atT4 := []Change{
		{Kind: Changed, Subject: SubjectValue, At: t4, Source: "collector:snmp", ID: "sw1", Name: "mtu", State: Observed, Old: "1500", New: "9000"},
		{Kind: Changed, Subject: SubjectValue, At: t4, Source: "collector:snmp", ID: "sw1", Name: "mtu", State: Observed, Old: "9000", New: "9216"},
		{Kind: Changed, Subject: SubjectPlacement, At: t4, Source: "user:test", ID: "sw1", Old: "fra1", New: "ber1"},
	}

	for _, tc := range []struct {
		name     string
		from, to time.Time
		want     []Change
	}{
		{"from before the first change to after the last lists everything", t1.Add(-time.Second), t5, slices.Concat(atT1, atT2, atT3, atT4)},
		{"changes at from are excluded and changes at to included", t1, t3, slices.Concat(atT2, atT3)},
		{"a range around one point lists the changes made then", t3.Add(-time.Minute), t3.Add(time.Minute), atT3},
		{"a value changed twice is listed twice", t3, t4, atT4},
		{"a range without changes lists none", t4, t5, nil},
		{"an empty range lists none", t2, t2, nil},
		{"a reversed range lists none", t4, t1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := g.Changes(tc.from, tc.to); !slices.Equal(got, tc.want) {
				t.Errorf("Changes(%s, %s):\n got %+v\nwant %+v", tc.from.Format(time.TimeOnly), tc.to.Format(time.TimeOnly), got, tc.want)
			}
		})
	}

	t.Run("the changes lead from the earlier graph to the later one", func(t *testing.T) {
		before, after := g.At(t2), g.At(t4)
		first, last := map[attrKey]Change{}, map[attrKey]Change{}
		for _, c := range g.Changes(t2, t4) {
			if c.Subject != SubjectValue || c.ID != "sw1" {
				continue
			}
			k := attrKey{c.Name, c.State}
			if _, ok := first[k]; !ok {
				first[k] = c
			}
			last[k] = c
		}
		for k, c := range first {
			v, ok := before.Attr("sw1", k.state, k.name)
			if ok != (c.Kind == Changed) || v.Value != c.Old {
				t.Errorf("first change %+v does not start from At(t2) value %+v, %v", c, v, ok)
			}
		}
		for k, c := range last {
			if v, _ := after.Attr("sw1", k.state, k.name); v.Value != c.New || v.Source != c.Source || !v.At.Equal(c.At) {
				t.Errorf("last change %+v does not end at At(t4) value %+v", c, v)
			}
		}
		if len(last) != 2 {
			t.Errorf("changes of sw1 values in (t2, t4] = %v, want intended and observed mtu", last)
		}
	})
}
