package merge_test

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestContradictingIdentityKeysAreReported(t *testing.T) {
	req.Verifies(t, "NETMAP-R88")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(twoKeyTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	setup := func(t *testing.T) *graph.Graph {
		t.Helper()
		g := graph.New(reg)
		mustAddNode(t, g, "sw1", "switch",
			observed("serial", "S1"), observed("hostname", "core1"), observed("site", "fra1"), observed("os-version", "9.2"))
		return g
	}
	stage := func(t *testing.T, g *graph.Graph, attrs ...graph.AttrValue) merge.ElementPreview {
		t.Helper()
		before := snapshot(g)
		staged, err := merge.NewPending(g, reg).Stage(importer.Fragment{Nodes: []importer.NodeEntry{node("x", "switch", attrs...)}}, snmp)
		if err != nil {
			t.Fatalf("Stage: %v", err)
		}
		if snapshot(g) != before {
			t.Fatal("staging changed the graph")
		}
		if len(staged.Preview.Nodes) != 1 {
			t.Fatalf("preview nodes %+v; want one", staged.Preview.Nodes)
		}
		return staged.Preview.Nodes[0]
	}
	contradicting := func(e merge.ElementPreview) []string {
		var out []string
		for _, v := range e.Values {
			if v.ContradictsIdentity {
				out = append(out, v.Name)
			}
		}
		return out
	}

	t.Run("other serial for the same hostname and site", func(t *testing.T) {
		g := setup(t)
		e := stage(t, g, observed("hostname", "core1"), observed("site", "fra1"), observed("serial", "S9"))
		if e.ID != "sw1" || !reflect.DeepEqual(e.MatchedBy, []string{"hostname", "site"}) {
			t.Fatalf("preview element %q matched by %q; want sw1 by hostname and site", e.ID, e.MatchedBy)
		}
		want := []merge.ValuePreview{{
			Action: merge.Change, Name: "serial", State: graph.Observed,
			Old: &merge.SourcedValue{Value: "S1", Source: snmp}, New: &merge.SourcedValue{Value: "S9", Source: snmp},
			ContradictsIdentity: true,
		}}
		if !reflect.DeepEqual(e.Values, want) {
			t.Fatalf("preview values %+v; want %+v", e.Values, want)
		}
		wantAttr(t, g, "sw1", graph.Observed, "serial", "S1", snmp)
	})
	t.Run("other hostname for the same serial", func(t *testing.T) {
		g := setup(t)
		e := stage(t, g, observed("serial", "S1"), observed("hostname", "core9"))
		if !reflect.DeepEqual(e.MatchedBy, []string{"serial"}) {
			t.Fatalf("matched by %q; want serial", e.MatchedBy)
		}
		if got := contradicting(e); !reflect.DeepEqual(got, []string{"hostname"}) {
			t.Fatalf("contradicting values %q; want hostname", got)
		}
	})

	notContradicting := []struct {
		name  string
		attrs []graph.AttrValue
	}{
		{"same serial", []graph.AttrValue{observed("hostname", "core1"), observed("site", "fra1"), observed("serial", "S1"), observed("os-version", "9.3")}},
		{"serial in the other state", []graph.AttrValue{observed("hostname", "core1"), observed("site", "fra1"), intended("serial", "S9")}},
		{"other value of an attribute outside every key", []graph.AttrValue{observed("serial", "S1"), observed("os-version", "9.3")}},
		{"all keys match", []graph.AttrValue{observed("serial", "S1"), observed("hostname", "core1"), observed("site", "fra1"), observed("os-version", "9.3")}},
	}
	for _, tc := range notContradicting {
		t.Run(tc.name, func(t *testing.T) {
			if got := contradicting(stage(t, setup(t), tc.attrs...)); len(got) > 0 {
				t.Fatalf("contradicting values %q; want none", got)
			}
		})
	}

	t.Run("serial given where none is stored", func(t *testing.T) {
		g := graph.New(reg)
		mustAddNode(t, g, "sw2", "switch", observed("hostname", "core2"), observed("site", "fra1"))
		if got := contradicting(stage(t, g, observed("hostname", "core2"), observed("site", "fra1"), observed("serial", "S2"))); len(got) > 0 {
			t.Fatalf("contradicting values %q; want none", got)
		}
	})
}
