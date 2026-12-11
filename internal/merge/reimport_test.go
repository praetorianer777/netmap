package merge_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	_ "github.com/praetorianer777/netmap/internal/importer/iproute2"
	_ "github.com/praetorianer777/netmap/internal/importer/lldpd"
	_ "github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

type reimportInput struct {
	importer string
	file     string
}

func (in reimportInput) String() string { return in.importer + "/" + in.file }

func (in reimportInput) load(t *testing.T, host string) importer.Fragment {
	t.Helper()
	imp, ok := importer.Default().Get(in.importer)
	if !ok {
		t.Fatalf("importer %q is not registered", in.importer)
	}
	data, err := os.ReadFile(filepath.Join("..", "importer", in.importer, "testdata", in.file))
	if err != nil {
		t.Fatal(err)
	}
	frag, err := importer.ImportFor(imp, data, host, host)
	if err != nil {
		t.Fatalf("Import %s: %v", in, err)
	}
	return frag
}

var reimportInputs = []reimportInput{
	{"netplan", "web01.yaml"},
	{"iproute2", "web01-addr.json"},
	{"iproute2", "web01-link.json"},
	{"lldpd", "single.json"},
	{"lldpd", "multi.json"},
	{"lldpd", "multi.json0"},
	{"lldpd", "leaf1.json"},
}

// graphState is everything the graph holds about its nodes and links: the
// elements, every stored value with its source and time, and the
// rides-over relations.
type graphState struct {
	Nodes     []graph.Node
	Links     []graph.Link
	Values    map[string]graph.Value
	RidesOver map[graph.ID][]graph.ID
}

func stateOf(t *testing.T, g *graph.Graph, reg *types.Registry) graphState {
	t.Helper()
	s := graphState{Nodes: g.Nodes(), Links: g.Links(), Values: map[string]graph.Value{}, RidesOver: map[graph.ID][]graph.ID{}}
	record := func(id graph.ID, typeName string, typ types.Type, ok bool) {
		if !ok {
			t.Fatalf("element %q has undefined type %q", id, typeName)
		}
		for _, a := range typ.Attributes {
			for _, st := range []graph.State{graph.Intended, graph.Observed} {
				if v, ok := g.Attr(id, st, a.Name); ok {
					s.Values[fmt.Sprintf("%s %s %s", id, st, a.Name)] = v
				}
			}
		}
		if over := g.RidesOver(id); len(over) > 0 {
			s.RidesOver[id] = over
		}
	}
	for _, n := range s.Nodes {
		typ, ok := reg.NodeType(n.Type)
		record(n.ID, n.Type, typ, ok)
	}
	for _, l := range s.Links {
		typ, ok := reg.LinkType(l.Type)
		record(l.ID, l.Type, typ, ok)
	}
	return s
}

func computeApply(t *testing.T, g *graph.Graph, reg *types.Registry, frag importer.Fragment) (merge.Plan, merge.Preview) {
	t.Helper()
	p, err := merge.Compute(g, reg, frag)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	pv := p.Preview(g)
	if err := merge.Apply(g, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return p, pv
}

// wantNoOp imports frag into g, which holds it already, and fails unless
// the plan and preview are empty and the graph is unchanged.
func wantNoOp(t *testing.T, g *graph.Graph, reg *types.Registry, frag importer.Fragment) {
	t.Helper()
	before := stateOf(t, g, reg)
	p, pv := computeApply(t, g, reg, frag)
	if !p.Empty() {
		t.Errorf("Plan.Empty() = false; plan: %+v", p)
	}
	if !pv.Empty() {
		t.Errorf("Preview.Empty() = false; preview: %+v", pv)
	}
	if after := stateOf(t, g, reg); !reflect.DeepEqual(after, before) {
		t.Errorf("graph changed on reimport:\nbefore %+v\nafter  %+v", before, after)
	}
}

func elementCount(g *graph.Graph) int { return len(g.Nodes()) + len(g.Links()) }

func TestReimportIsNoOp(t *testing.T) {
	req.Verifies(t, "NETMAP-R23")
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	const host = "web01"

	for _, in := range reimportInputs {
		t.Run(in.String(), func(t *testing.T) {
			g := graph.New(reg)
			if p, _ := computeApply(t, g, reg, in.load(t, host)); p.Empty() {
				t.Fatal("first import planned nothing")
			}
			wantNoOp(t, g, reg, in.load(t, host))
		})
	}

	t.Run("mixed sequence for one host", func(t *testing.T) {
		g := graph.New(reg)
		for _, in := range reimportInputs {
			computeApply(t, g, reg, in.load(t, host))
		}
		for _, in := range reimportInputs {
			t.Run(in.String(), func(t *testing.T) { wantNoOp(t, g, reg, in.load(t, host)) })
		}
	})

	t.Run("same values from another source", func(t *testing.T) {
		const other = "collector:snmp"
		for _, in := range reimportInputs {
			t.Run(in.String(), func(t *testing.T) {
				g := graph.New(reg)
				computeApply(t, g, reg, in.load(t, host))
				count := elementCount(g)

				frag := withSource(in.load(t, host), other)
				p, pv := computeApply(t, g, reg, frag)
				if got := elementCount(g); got != count {
					t.Errorf("graph holds %d elements after the import from %q; want %d", got, other, count)
				}
				if len(p.RidesOver) > 0 || slices.ContainsFunc(p.Nodes, func(c merge.NodeChange) bool { return c.New }) ||
					slices.ContainsFunc(p.Links, func(c merge.LinkChange) bool { return c.New }) {
					t.Errorf("plan adds elements or relations: %+v", p)
				}
				if pv.Empty() {
					t.Error("preview is empty; want every value as change-source")
				}
				for _, e := range slices.Concat(pv.Nodes, pv.Links) {
					for _, v := range e.Values {
						if v.Action != merge.ChangeSource {
							t.Errorf("%s %s %s: action %s; want %s", e.ID, v.State, v.Name, v.Action, merge.ChangeSource)
						}
					}
				}
				wantNoOp(t, g, reg, withSource(in.load(t, host), other))
			})
		}
	})
}

func withSource(frag importer.Fragment, source string) importer.Fragment {
	for _, n := range frag.Nodes {
		for i := range n.Attrs {
			n.Attrs[i].Source = source
		}
	}
	for _, l := range frag.Links {
		for i := range l.Attrs {
			l.Attrs[i].Source = source
		}
	}
	return frag
}
