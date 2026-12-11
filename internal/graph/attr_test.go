package graph

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestValueProvenance(t *testing.T) {
	req.Verifies(t, "NETMAP-R13")

	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	clock := t0
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }
	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
		t.Fatal(err)
	}

	set := func(id ID, name, value, source string) {
		t.Helper()
		if err := g.SetAttr(id, Observed, name, value, source); err != nil {
			t.Fatal(err)
		}
	}
	want := func(id ID, name string, w Value) {
		t.Helper()
		got, ok := g.Attr(id, Observed, name)
		if !ok || got != w {
			t.Errorf("Attr(%s, %s) = %+v, %v; want %+v", id, name, got, ok, w)
		}
	}

	set("sw1", "hostname", "sw1.fra1", "importer:netplan")
	set("cable1", "speed", "100G", "collector:snmp")
	want("sw1", "hostname", Value{"sw1.fra1", "importer:netplan", t0})
	want("cable1", "speed", Value{"100G", "collector:snmp", t0})

	t.Run("a newer value records its own source and time", func(t *testing.T) {
		clock = t0.Add(time.Hour)
		set("sw1", "hostname", "sw1-fra1", "user:alice")
		want("sw1", "hostname", Value{"sw1-fra1", "user:alice", t0.Add(time.Hour)})
		want("cable1", "speed", Value{"100G", "collector:snmp", t0})
	})

	t.Run("a value without source is rejected", func(t *testing.T) {
		if err := g.SetAttr("sw2", Observed, "hostname", "sw2", ""); !errors.Is(err, ErrNoSource) {
			t.Fatalf("got %v, want ErrNoSource", err)
		}
		if _, ok := g.Attr("sw2", Observed, "hostname"); ok {
			t.Error("rejected value was stored")
		}
	})

	t.Run("a value for an unknown element is rejected", func(t *testing.T) {
		if err := g.SetAttr("ghost", Observed, "hostname", "x", "user:alice"); !errors.Is(err, ErrUnknownElement) {
			t.Fatalf("got %v, want ErrUnknownElement", err)
		}
		if _, ok := g.Attr("ghost", Observed, "hostname"); ok {
			t.Error("rejected value was stored")
		}
	})
}

func TestIntendedObservedSeparate(t *testing.T) {
	req.Verifies(t, "NETMAP-R14")

	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	clock := t0
	g := New(anyTypes{})
	g.now = func() time.Time { return clock }
	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})

	set := func(state State, value, source string) {
		t.Helper()
		if err := g.SetAttr("sw1", state, "mtu", value, source); err != nil {
			t.Fatal(err)
		}
	}
	want := func(state State, w Value) {
		t.Helper()
		got, ok := g.Attr("sw1", state, "mtu")
		if !ok || got != w {
			t.Errorf("Attr(sw1, %s, mtu) = %+v, %v; want %+v", state, got, ok, w)
		}
	}

	set(Intended, "9216", "user:alice")
	if _, ok := g.Attr("sw1", Observed, "mtu"); ok {
		t.Error("an intended value appeared as observed")
	}

	clock = t0.Add(time.Minute)
	set(Observed, "1500", "collector:snmp")
	want(Intended, Value{"9216", "user:alice", t0})
	want(Observed, Value{"1500", "collector:snmp", t0.Add(time.Minute)})

	clock = t0.Add(2 * time.Minute)
	set(Intended, "9000", "importer:netplan")
	want(Intended, Value{"9000", "importer:netplan", t0.Add(2 * time.Minute)})
	want(Observed, Value{"1500", "collector:snmp", t0.Add(time.Minute)})

	if err := g.SetAttr("sw1", "planned", "mtu", "1", "user:alice"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("got %v, want ErrInvalidState", err)
	}
	if _, ok := g.Attr("sw1", "planned", "mtu"); ok {
		t.Error("value with an invalid state was stored")
	}
}

func TestAttrsListsEveryValueInOrder(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	g := New(anyTypes{})
	g.now = func() time.Time { return t0 }
	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
	for _, a := range []AttrValue{
		{"serial", Observed, "S2", "collector:snmp"},
		{"hostname", Observed, "sw1", "collector:snmp"},
		{"serial", Intended, "S1", "importer:netplan"},
	} {
		if err := g.SetAttr("sw1", a.State, a.Name, a.Value, a.Source); err != nil {
			t.Fatal(err)
		}
	}
	want := []NamedValue{
		{"hostname", Observed, Value{"sw1", "collector:snmp", t0}},
		{"serial", Intended, Value{"S1", "importer:netplan", t0}},
		{"serial", Observed, Value{"S2", "collector:snmp", t0}},
	}
	if got := g.Attrs("sw1"); !slices.Equal(got, want) {
		t.Errorf("Attrs(sw1) = %+v, want %+v", got, want)
	}
	if got := g.Attrs("nope"); len(got) != 0 {
		t.Errorf("Attrs(nope) = %+v, want none", got)
	}
}
