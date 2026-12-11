package merge_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

// content renders what snapshot renders except value timestamps, so that
// two graphs built by the same steps at different times compare equal.
func content(g *graph.Graph) string {
	var b strings.Builder
	ids := []graph.ID{}
	for _, n := range g.Nodes() {
		fmt.Fprintf(&b, "node %+v\n", n)
		ids = append(ids, n.ID)
	}
	for _, l := range g.Links() {
		fmt.Fprintf(&b, "link %+v\n", l)
		ids = append(ids, l.ID)
	}
	for _, id := range ids {
		for _, name := range previewAttrs {
			for _, s := range []graph.State{graph.Intended, graph.Observed} {
				if v, ok := g.Attr(id, s, name); ok {
					fmt.Fprintf(&b, "attr %s %s %s %q %q\n", id, s, name, v.Value, v.Source)
				}
			}
		}
		fmt.Fprintf(&b, "rides %s %v\n", id, g.RidesOver(id))
	}
	return b.String()
}

func pendingGraph(t *testing.T) (*graph.Graph, *types.Registry) {
	t.Helper()
	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(previewTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(reg)
	if err := g.AddNode(graph.Node{ID: "r1", Type: "router", Layer: graph.Physical},
		graph.AttrValue{Name: "serial", State: graph.Intended, Value: "S1", Source: sourceA},
		graph.AttrValue{Name: "hostname", State: graph.Intended, Value: "core1", Source: sourceA}); err != nil {
		t.Fatal(err)
	}
	return g, reg
}

func pendingFragment() importer.Fragment {
	val := func(state graph.State, name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: state, Value: value, Source: sourceB}
	}
	return importer.Fragment{
		Nodes: []importer.NodeEntry{
			{Node: graph.Node{ID: "f-router", Type: "router", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				val(graph.Intended, "serial", "S1"),
				val(graph.Intended, "hostname", "core2"),
			}},
			{Node: graph.Node{ID: "f-eth0", Type: "interface", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				val(graph.Observed, "mac", "M1"),
				val(graph.Observed, "name", "eth0"),
			}},
		},
		Links: []importer.LinkEntry{
			{Link: graph.Link{ID: "f-port", Type: "port", Layer: graph.Physical, A: "f-router", B: "f-eth0"},
				Attrs: []graph.AttrValue{val(graph.Observed, "label", "P-1")}},
		},
		RidesOver: []importer.RidesOver{{Upper: "f-port", Lower: "f-eth0"}},
	}
}

func TestApplyOnlyAfterConfirm(t *testing.T) {
	req.Verifies(t, "NETMAP-R22")

	t.Run("staging changes nothing and confirming applies the preview", func(t *testing.T) {
		g, reg := pendingGraph(t)
		p := merge.NewPending(g, reg)
		before := snapshot(g)
		s, err := p.Stage(pendingFragment(), sourceB)
		if err != nil {
			t.Fatalf("Stage: %v", err)
		}
		if after := snapshot(g); after != before {
			t.Fatalf("graph changed by Stage:\nbefore:\n%s\nafter:\n%s", before, after)
		}
		if s.ID == "" || s.Source != sourceB {
			t.Errorf("Stage = ID %q, Source %q; want an ID and source %q", s.ID, s.Source, sourceB)
		}

		twin, _ := pendingGraph(t)
		plan, err := merge.Compute(twin, reg, pendingFragment())
		if err != nil {
			t.Fatal(err)
		}
		if want := plan.Preview(twin); !reflect.DeepEqual(s.Preview, want) {
			t.Fatalf("staged preview = %+v; want %+v", s.Preview, want)
		}
		if s.Preview.Empty() {
			t.Fatal("staged preview is empty; the test needs changes to confirm")
		}

		got, err := p.Get(s.ID)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if !reflect.DeepEqual(got, s) {
			t.Errorf("Get = %+v; want %+v", got, s)
		}
		if after := snapshot(g); after != before {
			t.Fatalf("graph changed by Get:\nbefore:\n%s\nafter:\n%s", before, after)
		}

		if err := p.Confirm(s.ID); err != nil {
			t.Fatalf("Confirm: %v", err)
		}
		plan.Source = sourceB
		if err := merge.Apply(twin, plan); err != nil {
			t.Fatal(err)
		}
		if gc, wc := content(g), content(twin); gc != wc {
			t.Fatalf("graph after Confirm:\n%s\nwant what applying the preview gives:\n%s", gc, wc)
		}
		if _, err := p.Get(s.ID); !errors.Is(err, merge.ErrUnknownImport) {
			t.Errorf("Get after Confirm: err = %v; want ErrUnknownImport", err)
		}
		if err := p.Confirm(s.ID); !errors.Is(err, merge.ErrUnknownImport) {
			t.Errorf("second Confirm: err = %v; want ErrUnknownImport", err)
		}
	})

	t.Run("discarding changes nothing", func(t *testing.T) {
		g, reg := pendingGraph(t)
		p := merge.NewPending(g, reg)
		before := snapshot(g)
		s, err := p.Stage(pendingFragment(), sourceB)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Discard(s.ID); err != nil {
			t.Fatalf("Discard: %v", err)
		}
		if after := snapshot(g); after != before {
			t.Fatalf("graph changed by Stage and Discard:\nbefore:\n%s\nafter:\n%s", before, after)
		}
		for name, call := range map[string]func(string) error{
			"Confirm": p.Confirm,
			"Discard": p.Discard,
			"Get":     func(id string) error { _, err := p.Get(id); return err },
		} {
			if err := call(s.ID); !errors.Is(err, merge.ErrUnknownImport) {
				t.Errorf("%s after Discard: err = %v; want ErrUnknownImport", name, err)
			}
		}
		if after := snapshot(g); after != before {
			t.Fatalf("graph changed after Discard:\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	t.Run("a staged fragment changed by its caller is applied as staged", func(t *testing.T) {
		g, reg := pendingGraph(t)
		p := merge.NewPending(g, reg)
		frag := pendingFragment()
		s, err := p.Stage(frag, sourceB)
		if err != nil {
			t.Fatal(err)
		}
		frag.Nodes[0].Attrs[1].Value = "sneaky"
		if err := p.Confirm(s.ID); err != nil {
			t.Fatalf("Confirm: %v", err)
		}
		wantAttr(t, g, "r1", graph.Intended, "hostname", "core2", sourceB)
	})

	t.Run("unknown IDs", func(t *testing.T) {
		g, reg := pendingGraph(t)
		p := merge.NewPending(g, reg)
		before := snapshot(g)
		for _, id := range []string{"", "no-such-import"} {
			if _, err := p.Get(id); !errors.Is(err, merge.ErrUnknownImport) {
				t.Errorf("Get(%q): err = %v; want ErrUnknownImport", id, err)
			}
			if err := p.Confirm(id); !errors.Is(err, merge.ErrUnknownImport) {
				t.Errorf("Confirm(%q): err = %v; want ErrUnknownImport", id, err)
			}
			if err := p.Discard(id); !errors.Is(err, merge.ErrUnknownImport) {
				t.Errorf("Discard(%q): err = %v; want ErrUnknownImport", id, err)
			}
		}
		if after := snapshot(g); after != before {
			t.Fatalf("graph changed:\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	t.Run("an import that fails to compute is not staged", func(t *testing.T) {
		g, reg := pendingGraph(t)
		p := merge.NewPending(g, reg)
		before := snapshot(g)
		frag := pendingFragment()
		frag.Nodes[0].Node.Type = "no-such-type"
		if s, err := p.Stage(frag, sourceB); err == nil {
			t.Fatalf("Stage = %+v; want an error", s)
		}
		if after := snapshot(g); after != before {
			t.Fatalf("graph changed:\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	t.Run("a change to the graph after staging refuses the confirm", func(t *testing.T) {
		for name, change := range map[string]func(*graph.Graph) error{
			"element the plan adds now taken": func(g *graph.Graph) error {
				return g.AddNode(graph.Node{ID: "interface:M1", Type: "interface", Layer: graph.Physical},
					graph.AttrValue{Name: "mac", State: graph.Intended, Value: "M9", Source: sourceA})
			},
			"old value shown in the preview changed": func(g *graph.Graph) error {
				return g.SetAttr("r1", graph.Intended, "hostname", "core3", sourceA)
			},
			"value the plan sets now already set": func(g *graph.Graph) error {
				return g.SetAttr("r1", graph.Intended, "hostname", "core2", sourceB)
			},
			"identity now matches an existing node": func(g *graph.Graph) error {
				return g.AddNode(graph.Node{ID: "i1", Type: "interface", Layer: graph.Physical},
					graph.AttrValue{Name: "mac", State: graph.Intended, Value: "M1", Source: sourceA})
			},
		} {
			t.Run(name, func(t *testing.T) {
				g, reg := pendingGraph(t)
				p := merge.NewPending(g, reg)
				s, err := p.Stage(pendingFragment(), sourceB)
				if err != nil {
					t.Fatal(err)
				}
				if err := change(g); err != nil {
					t.Fatal(err)
				}
				before := snapshot(g)
				if err := p.Confirm(s.ID); !errors.Is(err, merge.ErrPreviewOutdated) {
					t.Fatalf("Confirm: err = %v; want ErrPreviewOutdated", err)
				}
				if after := snapshot(g); after != before {
					t.Fatalf("refused Confirm changed the graph:\nbefore:\n%s\nafter:\n%s", before, after)
				}
				if _, err := p.Get(s.ID); !errors.Is(err, merge.ErrUnknownImport) {
					t.Errorf("Get after refused Confirm: err = %v; want ErrUnknownImport", err)
				}
				again, err := p.Stage(pendingFragment(), sourceB)
				if err != nil {
					t.Fatalf("staging again: %v", err)
				}
				if err := p.Confirm(again.ID); err != nil {
					t.Errorf("Confirm of the fresh preview: %v", err)
				}
			})
		}
	})

	t.Run("a change elsewhere in the graph does not refuse the confirm", func(t *testing.T) {
		g, reg := pendingGraph(t)
		p := merge.NewPending(g, reg)
		s, err := p.Stage(pendingFragment(), sourceB)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.AddNode(graph.Node{ID: "r2", Type: "router", Layer: graph.Physical},
			graph.AttrValue{Name: "serial", State: graph.Intended, Value: "S2", Source: sourceA}); err != nil {
			t.Fatal(err)
		}
		if err := p.Confirm(s.ID); err != nil {
			t.Fatalf("Confirm: %v", err)
		}
		wantAttr(t, g, "r1", graph.Intended, "hostname", "core2", sourceB)
	})

	t.Run("concurrent confirms of one import apply it once", func(t *testing.T) {
		g, reg := pendingGraph(t)
		p := merge.NewPending(g, reg)
		s, err := p.Stage(pendingFragment(), sourceB)
		if err != nil {
			t.Fatal(err)
		}
		other, err := p.Stage(importer.Fragment{Nodes: []importer.NodeEntry{
			{Node: graph.Node{ID: "f-r2", Type: "router", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				{Name: "serial", State: graph.Intended, Value: "S2", Source: "importer:lldpd"},
			}},
		}}, "importer:lldpd")
		if err != nil {
			t.Fatal(err)
		}
		const n = 16
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				switch i % 4 {
				case 0:
					_, errs[i] = p.Stage(pendingFragment(), sourceB)
				case 1:
					_, errs[i] = p.Get(s.ID)
					if errors.Is(errs[i], merge.ErrUnknownImport) {
						errs[i] = nil
					}
				default:
					errs[i] = p.Confirm(s.ID)
				}
			})
		}
		wg.Go(func() {
			if err := p.Confirm(other.ID); err != nil {
				t.Errorf("Confirm of the other import: %v", err)
			}
		})
		wg.Wait()
		applied := 0
		for i, err := range errs {
			switch {
			case i%4 < 2:
				if err != nil {
					t.Errorf("call %d: %v", i, err)
				}
			case err == nil:
				applied++
			case !errors.Is(err, merge.ErrUnknownImport):
				t.Errorf("Confirm %d: err = %v; want nil or ErrUnknownImport", i, err)
			}
		}
		if applied != 1 {
			t.Errorf("%d confirms succeeded; want 1", applied)
		}
		wantAttr(t, g, "r1", graph.Intended, "hostname", "core2", sourceB)
		if _, ok := g.Node("router:S2"); !ok {
			t.Error("other import not applied")
		}
	})
}
