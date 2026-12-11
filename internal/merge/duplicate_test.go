package merge_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestImportWithDuplicateElementIsRejected(t *testing.T) {
	req.Verifies(t, "NETMAP-R84")

	val := func(state graph.State, name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: state, Value: value, Source: sourceB}
	}
	router := func(id graph.ID, attrs ...graph.AttrValue) importer.NodeEntry {
		return importer.NodeEntry{Node: graph.Node{ID: id, Type: "router", Layer: graph.Physical}, Attrs: attrs}
	}
	nic := func(id graph.ID, mac string) importer.NodeEntry {
		return importer.NodeEntry{Node: graph.Node{ID: id, Type: "interface", Layer: graph.Physical},
			Attrs: []graph.AttrValue{val(graph.Observed, "mac", mac)}}
	}
	port := func(id, a, b graph.ID, label string) importer.LinkEntry {
		return importer.LinkEntry{Link: graph.Link{ID: id, Type: "port", Layer: graph.Physical, A: a, B: b},
			Attrs: []graph.AttrValue{val(graph.Observed, "label", label)}}
	}

	rejected := []struct {
		name       string
		frag       importer.Fragment
		first, dup string
	}{
		{"two nodes", importer.Fragment{Nodes: []importer.NodeEntry{
			router("edge-a", val(graph.Observed, "serial", "S9"), val(graph.Observed, "hostname", "edge1")),
			router("edge-b", val(graph.Observed, "serial", "S9"), val(graph.Observed, "hostname", "edge2")),
		}}, "edge-a", "edge-b"},
		{"two nodes giving the identity in different states", importer.Fragment{Nodes: []importer.NodeEntry{
			router("edge-a", val(graph.Intended, "serial", "S9")),
			router("edge-b", val(graph.Observed, "serial", "S9")),
		}}, "edge-a", "edge-b"},
		{"two nodes matching an element of the graph", importer.Fragment{Nodes: []importer.NodeEntry{
			router("core-a", val(graph.Observed, "serial", "S1"), val(graph.Observed, "hostname", "core2")),
			router("core-b", val(graph.Observed, "serial", "S1"), val(graph.Observed, "hostname", "core3")),
		}}, "core-a", "core-b"},
		{"two links", importer.Fragment{
			Nodes: []importer.NodeEntry{router("r", val(graph.Observed, "serial", "S1")), nic("n0", "M1"), nic("n1", "M2")},
			Links: []importer.LinkEntry{port("p0", "r", "n0", "P-9"), port("p1", "r", "n1", "P-9")},
		}, "p0", "p1"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			g, reg := pendingGraph(t)
			before := snapshot(g)
			_, err := merge.Compute(g, reg, tc.frag)
			if !errors.Is(err, merge.ErrDuplicateIdentity) {
				t.Fatalf("Compute: err = %v; want ErrDuplicateIdentity", err)
			}
			for _, id := range []string{tc.first, tc.dup} {
				if !strings.Contains(err.Error(), `"`+id+`"`) {
					t.Errorf("error %q does not name element %q", err, id)
				}
			}

			p := merge.NewPending(g, reg)
			if s, err := p.Stage(tc.frag, sourceB); !errors.Is(err, merge.ErrDuplicateIdentity) {
				t.Fatalf("Stage = %+v, %v; want ErrDuplicateIdentity", s, err)
			}
			if after := snapshot(g); after != before {
				t.Fatalf("rejected import changed the graph:\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}

	accepted := []struct {
		name string
		frag importer.Fragment
	}{
		{"same type, different identity", importer.Fragment{Nodes: []importer.NodeEntry{
			router("edge-a", val(graph.Observed, "serial", "S8")),
			router("edge-b", val(graph.Observed, "serial", "S9")),
		}}},
		{"same identity value, different types", importer.Fragment{
			Nodes: []importer.NodeEntry{router("r", val(graph.Observed, "serial", "X1")), nic("n", "X1")},
			Links: []importer.LinkEntry{port("p", "r", "n", "X1")},
		}},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			g, reg := pendingGraph(t)
			p := merge.NewPending(g, reg)
			s, err := p.Stage(tc.frag, sourceB)
			if err != nil {
				t.Fatalf("Stage: %v", err)
			}
			if err := p.Confirm(s.ID); err != nil {
				t.Fatalf("Confirm: %v", err)
			}
		})
	}
}
