package kubectl_test

import (
	"os"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/kubectl"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/types"
)

const (
	clusterName = "fake-cluster"
	source      = "kubectl:fake-cluster"
	fixture     = "testdata/fake-cluster.json"
)

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func builtin(t *testing.T) *types.Registry {
	t.Helper()
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	return reg
}

func importInput(t *testing.T, input []byte) importer.Fragment {
	t.Helper()
	frag, err := kubectl.Importer{}.ImportHost(input, source, clusterName)
	if err != nil {
		t.Fatalf("ImportHost: %v", err)
	}
	for _, n := range frag.Nodes {
		for _, a := range n.Attrs {
			if a.State != graph.Observed || a.Source != source {
				t.Errorf("node %q attribute %q: state %q source %q; want observed from %q", n.Node.ID, a.Name, a.State, a.Source, source)
			}
		}
	}
	return frag
}

// byKey returns the nodes of typ in frag by key, the values of keyAttrs
// joined with "/", each with its attributes.
func byKey(frag importer.Fragment, typ string, keyAttrs ...string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, n := range frag.Nodes {
		if n.Node.Type != typ {
			continue
		}
		a := attrs(n)
		key := ""
		for i, k := range keyAttrs {
			if i > 0 {
				key += "/"
			}
			key += a[k]
		}
		out[key] = a
	}
	return out
}

func attrs(n importer.NodeEntry) map[string]string {
	m := map[string]string{}
	for _, a := range n.Attrs {
		m[a.Name] = a.Value
	}
	return m
}

// ridesOver returns, for every rides-over relation of frag whose upper
// node has type upper, the pair of keys of upper and lower node, as byKey
// spells them through keyOf.
func ridesOver(frag importer.Fragment, upper string, keyOf func(importer.NodeEntry) string) map[string][]string {
	nodes := map[graph.ID]importer.NodeEntry{}
	for _, n := range frag.Nodes {
		nodes[n.Node.ID] = n
	}
	out := map[string][]string{}
	for _, r := range frag.RidesOver {
		u, l := nodes[r.Upper], nodes[r.Lower]
		if u.Node.Type != upper {
			continue
		}
		out[keyOf(u)] = append(out[keyOf(u)], l.Node.Type+" "+keyOf(l))
	}
	return out
}

func mergeInto(t *testing.T, g *graph.Graph, reg *types.Registry, f importer.Fragment) merge.Plan {
	t.Helper()
	p, err := merge.Compute(g, reg, f)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if err := merge.Apply(g, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return p
}
