package graph_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestMalformedObservedValuesAreKeptAndFlagged(t *testing.T) {
	req.Verifies(t, "NETMAP-R78")

	reg, err := types.Load(fstest.MapFS{"x.yaml": {Data: []byte(driftTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	observed := func(name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Observed, Value: value, Source: "collector:snmp"}
	}

	var records []graph.Record
	g := graph.New(reg)
	g.OnCommit(func(r graph.Record) { records = append(records, r) })
	if err := g.AddNode(graph.Node{ID: "r1", Type: "router", Layer: graph.L3},
		identity("hostname", "r1"), observed("mac", "00:1a:2b:3c:4d")); err != nil {
		t.Fatalf("node with a malformed observed value: %v", err)
	}
	if err := g.AddNode(graph.Node{ID: "r2", Type: "router", Layer: graph.L3}, identity("hostname", "r2")); err != nil {
		t.Fatal(err)
	}
	if err := g.AddLink(graph.Link{ID: "c1", Type: "cable", Layer: graph.Physical, A: "r1", B: "r2"}, identity("circuit-id", "c1")); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		id          graph.ID
		state       graph.State
		name, value string
	}{
		{"r1", graph.Intended, "loopback", "192.0.2.1"},
		{"r1", graph.Observed, "loopback", "192.0.2.256"},
		{"r1", graph.Observed, "mtu", "9216 bytes"},
		{"r1", graph.Intended, "network", "10.0.0.0/24"},
		{"r1", graph.Observed, "network", "10.0.0.0/24"},
		{"r2", graph.Observed, "shutdown", "yes"},
		{"r2", graph.Observed, "mtu", "1500"},
		{"c1", graph.Intended, "peer", "2001:db8::1"},
		{"c1", graph.Observed, "peer", "2001:db8::g"},
	} {
		if err := g.SetAttr(s.id, s.state, s.name, s.value, "collector:snmp"); err != nil {
			t.Fatalf("%s %s %s = %q: %v", s.id, s.state, s.name, s.value, err)
		}
	}

	t.Run("intended values are still checked strictly", func(t *testing.T) {
		err := g.SetAttr("r2", graph.Intended, "mtu", "9216 bytes", "user:alice")
		if !errors.Is(err, graph.ErrInvalidValue) || !errors.Is(err, types.ErrInvalidValue) {
			t.Errorf("malformed intended value: got %v, want ErrInvalidValue", err)
		}
		if _, ok := g.Attr("r2", graph.Intended, "mtu"); ok {
			t.Error("malformed intended value was stored")
		}
		err = g.AddNode(graph.Node{ID: "r3", Type: "router", Layer: graph.L3},
			identity("hostname", "r3"), graph.AttrValue{Name: "mac", State: graph.Intended, Value: "nope", Source: "user:alice"})
		if !errors.Is(err, graph.ErrInvalidValue) {
			t.Errorf("node with a malformed intended value: got %v, want ErrInvalidValue", err)
		}
	})

	t.Run("observed values of an undeclared attribute are still refused", func(t *testing.T) {
		if err := g.SetAttr("r1", graph.Observed, "speed", "fast", "collector:snmp"); !errors.Is(err, graph.ErrUndeclaredAttribute) {
			t.Errorf("got %v, want ErrUndeclaredAttribute", err)
		}
	})

	malformed := []struct {
		id    graph.ID
		name  string
		value string
	}{
		{"c1", "peer", "2001:db8::g"},
		{"r1", "loopback", "192.0.2.256"},
		{"r1", "mac", "00:1a:2b:3c:4d"},
		{"r1", "mtu", "9216 bytes"},
		{"r2", "shutdown", "yes"},
	}

	replayed := graph.New(reg)
	for _, r := range records {
		if err := replayed.Replay(r); err != nil {
			t.Fatalf("Replay(%+v): %v", r, err)
		}
	}
	for name, gr := range map[string]*graph.Graph{
		"current":  g,
		"past":     g.At(time.Now().Add(time.Hour)),
		"replayed": replayed,
	} {
		t.Run(name+" graph keeps and marks the values", func(t *testing.T) {
			for _, m := range malformed {
				v, ok := gr.Attr(m.id, graph.Observed, m.name)
				if !ok || v.Value != m.value || v.Source != "collector:snmp" {
					t.Errorf("Attr(%s, observed, %s) = %+v, %v; want %q as written", m.id, m.name, v, ok, m.value)
				}
				if why := gr.Malformed(m.id, graph.Observed, m.name); !strings.Contains(why, m.value) {
					t.Errorf("Malformed(%s, observed, %s) = %q, want a reason naming %q", m.id, m.name, why, m.value)
				}
			}
			for _, ok := range []struct {
				id    graph.ID
				state graph.State
				name  string
			}{
				{"r1", graph.Intended, "loopback"},
				{"r1", graph.Observed, "network"},
				{"r2", graph.Observed, "mtu"},
				{"r1", graph.Intended, "hostname"},
				{"r2", graph.Intended, "mtu"},
				{"r1", graph.Observed, "speed"},
			} {
				if why := gr.Malformed(ok.id, ok.state, ok.name); why != "" {
					t.Errorf("Malformed(%s, %s, %s) = %q, want none", ok.id, ok.state, ok.name, why)
				}
			}

			drift := malformedDrift(gr, graph.DriftQuery{})
			if len(drift) != len(malformed) {
				t.Fatalf("Drift() = %+v, want exactly the %d malformed observed values", drift, len(malformed))
			}
			for i, m := range malformed {
				d := drift[i]
				if d.ID != m.id || d.Name != m.name || d.Observed.Value != m.value {
					t.Errorf("Drift()[%d] = %+v, want %s.%s observed %q", i, d, m.id, m.name, m.value)
				}
				want, hasIntended := gr.Attr(m.id, graph.Intended, m.name)
				if hasIntended && d.Intended != want {
					t.Errorf("Drift()[%d].Intended = %+v, want %+v", i, d.Intended, want)
				}
				if !hasIntended && d.Intended != (graph.Value{}) {
					t.Errorf("Drift()[%d].Intended = %+v, want none", i, d.Intended)
				}
			}
			if got := malformedDrift(gr, graph.DriftQuery{Attrs: []string{"mtu"}}); len(got) != 1 || got[0].ID != "r1" {
				t.Errorf("DriftOf(mtu) = %+v, want only the malformed MTU of r1", got)
			}
		})
	}

	t.Run("a well-formed observed value clears the mark", func(t *testing.T) {
		if err := g.SetAttr("r2", graph.Observed, "shutdown", "false", "collector:snmp"); err != nil {
			t.Fatal(err)
		}
		if why := g.Malformed("r2", graph.Observed, "shutdown"); why != "" {
			t.Errorf("Malformed after a valid value = %q, want none", why)
		}
		for _, d := range malformedDrift(g, graph.DriftQuery{}) {
			if d.ID == "r2" {
				t.Errorf("Drift() still lists %+v", d)
			}
		}
	})
}

func malformedDrift(g *graph.Graph, q graph.DriftQuery) []graph.Drift {
	return slices.DeleteFunc(g.DriftOf(q), func(d graph.Drift) bool {
		return g.Malformed(d.ID, graph.Observed, d.Name) == ""
	})
}
