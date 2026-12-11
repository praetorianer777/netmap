package graph

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestRemovedElementsStayInHistory(t *testing.T) {
	req.Verifies(t, "NETMAP-R62")

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var ts [8]time.Time
	for i := range ts {
		ts[i] = t1.Add(time.Duration(i) * time.Hour)
	}
	clock := ts[1]
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }

	mustAddLocation(t, g, Location{ID: "eu", Level: Region})
	if err := g.AddNode(Node{ID: "sw1", Layer: Physical}, AttrValue{"hostname", Observed, "sw1", "collector:snmp"}); err != nil {
		t.Fatal(err)
	}
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
	mustPlace(t, g, "sw1", "eu")

	clock = ts[2]
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}, AttrValue{"length-m", Intended, "5", "user:alice"}); err != nil {
		t.Fatal(err)
	}
	mustAddLink(t, g, Link{ID: "tunnel", Layer: Overlay, A: "sw1", B: "sw2"})

	clock = ts[3]
	mustRide(t, g, "tunnel", "cable1")
	mustSetAttr(t, g, "sw1", Intended, "mtu", "9216", "user:alice")

	clock = ts[4]
	if err := g.RemoveNode("sw1"); !errors.Is(err, ErrInUse) {
		t.Errorf("removing a node links end at: got %v, want ErrInUse", err)
	}
	if err := g.RemoveLink("cable1"); !errors.Is(err, ErrInUse) {
		t.Errorf("removing a link that carries another: got %v, want ErrInUse", err)
	}
	if err := g.RemoveLink("tunnel"); !errors.Is(err, ErrInUse) {
		t.Errorf("removing a link that rides over another: got %v, want ErrInUse", err)
	}
	if err := g.RemoveAttr("sw1", "mtu", Intended); err != nil {
		t.Fatal(err)
	}

	clock = ts[5]
	if err := g.RemoveRidesOver("tunnel", "cable1"); err != nil {
		t.Fatal(err)
	}

	clock = ts[6]
	for _, id := range []ID{"cable1", "tunnel"} {
		if err := g.RemoveLink(id); err != nil {
			t.Fatal(err)
		}
	}

	clock = ts[7]
	if err := g.RemoveNode("sw1"); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		at   time.Time
		want state
	}{
		{"before the first removal everything is there", ts[3], state{
			nodes: []ID{"sw1", "sw2"}, links: []ID{"cable1", "tunnel"}, rides: true,
			mtu: "9216", hostname: "sw1", length: "5", place: "eu",
		}},
		{"after removing the value only the value is gone", ts[4], state{
			nodes: []ID{"sw1", "sw2"}, links: []ID{"cable1", "tunnel"}, rides: true,
			hostname: "sw1", length: "5", place: "eu",
		}},
		{"after removing the relation the links still stand", ts[5], state{
			nodes: []ID{"sw1", "sw2"}, links: []ID{"cable1", "tunnel"},
			hostname: "sw1", length: "5", place: "eu",
		}},
		{"after removing the links their values are gone", ts[6], state{
			nodes: []ID{"sw1", "sw2"}, hostname: "sw1", place: "eu",
		}},
		{"after removing the node its values and placement are gone", ts[7], state{
			nodes: []ID{"sw2"},
		}},
		{"just before the node's removal it is still there", ts[7].Add(-time.Nanosecond), state{
			nodes: []ID{"sw1", "sw2"}, hostname: "sw1", place: "eu",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := stateOf(g.At(tc.at)); !got.equal(tc.want) {
				t.Errorf("At(%s):\n got %+v\nwant %+v", tc.at.Format(time.TimeOnly), got, tc.want)
			}
		})
	}
	if got, want := stateOf(g), stateOf(g.At(ts[7])); !got.equal(want) {
		t.Errorf("current graph %+v differs from At(latest) %+v", got, want)
	}

	t.Run("Changes lists the removals with their time and old values", func(t *testing.T) {
		want := []Change{
			{Kind: Removed, Subject: SubjectValue, At: ts[4], ID: "sw1", Name: "mtu", State: Intended, Old: "9216"},
			{Kind: Removed, Subject: SubjectRidesOver, At: ts[5], ID: "tunnel", Lower: "cable1"},
			{Kind: Removed, Subject: SubjectLink, At: ts[6], ID: "cable1"},
			{Kind: Removed, Subject: SubjectValue, At: ts[6], ID: "cable1", Name: "length-m", State: Intended, Old: "5"},
			{Kind: Removed, Subject: SubjectLink, At: ts[6], ID: "tunnel"},
			{Kind: Removed, Subject: SubjectNode, At: ts[7], ID: "sw1"},
			{Kind: Removed, Subject: SubjectValue, At: ts[7], ID: "sw1", Name: "hostname", State: Observed, Old: "sw1"},
			{Kind: Removed, Subject: SubjectPlacement, At: ts[7], ID: "sw1", Old: "eu"},
		}
		if got := g.Changes(ts[3], ts[7]); !slices.Equal(got, want) {
			t.Errorf("Changes:\n got %+v\nwant %+v", got, want)
		}
	})

	t.Run("a removed identifier can be added again without changing the past", func(t *testing.T) {
		clock = ts[7].Add(time.Hour)
		if err := g.AddNode(Node{ID: "sw1", Layer: L3}); err != nil {
			t.Fatal(err)
		}
		if n, _ := g.At(ts[6]).Node("sw1"); n.Layer != Physical {
			t.Errorf("At(t6) sw1 = %+v, want the removed physical node", n)
		}
		if _, ok := g.At(ts[7]).Node("sw1"); ok {
			t.Error("At(t7) still holds sw1")
		}
	})
}

func TestRemoveRefusals(t *testing.T) {
	g := New(requiredOnly{required: []string{"hostname"}})
	if err := g.AddNode(Node{ID: "sw1", Layer: Physical},
		AttrValue{"hostname", Intended, "sw1", "user:alice"},
		AttrValue{"hostname", Observed, "sw1", "collector:snmp"},
	); err != nil {
		t.Fatal(err)
	}
	if err := g.AddNode(Node{ID: "sw2", Layer: Physical}, AttrValue{"hostname", Observed, "sw2", "collector:snmp"}); err != nil {
		t.Fatal(err)
	}
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}, AttrValue{"hostname", Intended, "cable1", "user:alice"}); err != nil {
		t.Fatal(err)
	}
	before := len(g.history)

	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"unknown node", g.RemoveNode("nope"), ErrUnknownNode},
		{"a link is not a node", g.RemoveNode("cable1"), ErrUnknownNode},
		{"a node links end at", g.RemoveNode("sw2"), ErrInUse},
		{"unknown link", g.RemoveLink("sw1"), ErrUnknownElement},
		{"unknown relation", g.RemoveRidesOver("cable1", "sw1"), ErrUnknownRidesOver},
		{"value of an unknown element", g.RemoveAttr("nope", "hostname", Observed), ErrUnknownElement},
		{"value the element does not hold", g.RemoveAttr("sw1", "mtu", Observed), ErrUnknownValue},
		{"one of two values of a required attribute", g.RemoveAttr("sw1", "hostname", Observed), nil},
		{"last value of a required attribute", g.RemoveAttr("sw1", "hostname", Intended), ErrMissingRequired},
	} {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, tc.err, tc.want)
		}
	}
	if _, ok := g.Attr("sw1", Intended, "hostname"); !ok {
		t.Error("refused removal took the last hostname away")
	}

	if got := len(g.history) - before; got != 1 {
		t.Errorf("removals recorded %d changes, want only the one accepted", got)
	}
}

// requiredOnly accepts every type and attribute and marks the listed
// attributes as required for every type.
type requiredOnly struct {
	anyTypes
	required []string
}

func (r requiredOnly) Required(string) []string { return r.required }

type state struct {
	nodes, links []ID
	rides        bool
	mtu          string
	hostname     string
	length       string
	place        ID
}

func stateOf(g *Graph) state {
	var s state
	for _, n := range g.Nodes() {
		s.nodes = append(s.nodes, n.ID)
	}
	for _, l := range g.Links() {
		s.links = append(s.links, l.ID)
	}
	s.rides = slices.Contains(g.RidesOver("tunnel"), "cable1") && slices.Contains(g.Carries("cable1"), "tunnel")
	if v, ok := g.Attr("sw1", Intended, "mtu"); ok {
		s.mtu = v.Value
	}
	if v, ok := g.Attr("sw1", Observed, "hostname"); ok {
		s.hostname = v.Value
	}
	if v, ok := g.Attr("cable1", Intended, "length-m"); ok {
		s.length = v.Value
	}
	if loc, ok := g.LocationOf("sw1"); ok {
		s.place = loc.ID
	}
	if !slices.Contains(g.NodesIn("eu"), "sw1") && s.place != "" {
		s.place += " (not listed in NodesIn)"
	}
	return s
}

func (s state) equal(o state) bool {
	return slices.Equal(s.nodes, o.nodes) && slices.Equal(s.links, o.links) && s.rides == o.rides &&
		s.mtu == o.mtu && s.hostname == o.hostname && s.length == o.length && s.place == o.place
}
