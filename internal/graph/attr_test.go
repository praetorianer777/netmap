package graph

import (
	"errors"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestValueProvenance(t *testing.T) {
	req.Verifies(t, "NETMAP-R13")

	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	clock := t0
	g := New()
	g.now = func() time.Time { return clock }
	mustAddNode(t, g, Node{ID: "sw1", Layer: Physical})
	mustAddNode(t, g, Node{ID: "sw2", Layer: Physical})
	if err := g.AddLink(Link{ID: "cable1", Layer: Physical, A: "sw1", B: "sw2"}); err != nil {
		t.Fatal(err)
	}

	set := func(id ID, name, value, source string) {
		t.Helper()
		if err := g.SetAttr(id, name, value, source); err != nil {
			t.Fatal(err)
		}
	}
	want := func(id ID, name string, w Value) {
		t.Helper()
		got, ok := g.Attr(id, name)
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
		if err := g.SetAttr("sw2", "hostname", "sw2", ""); !errors.Is(err, ErrNoSource) {
			t.Fatalf("got %v, want ErrNoSource", err)
		}
		if _, ok := g.Attr("sw2", "hostname"); ok {
			t.Error("rejected value was stored")
		}
	})

	t.Run("a value for an unknown element is rejected", func(t *testing.T) {
		if err := g.SetAttr("ghost", "hostname", "x", "user:alice"); !errors.Is(err, ErrUnknownElement) {
			t.Fatalf("got %v, want ErrUnknownElement", err)
		}
		if _, ok := g.Attr("ghost", "hostname"); ok {
			t.Error("rejected value was stored")
		}
	})
}
