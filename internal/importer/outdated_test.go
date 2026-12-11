package importer_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const outdatedTypes = `
types:
  - name: lab-box
    kind: node
    layer: physical
    identity: [serial]
    attributes:
      - {name: serial}
      - {name: hostname}
  - name: lab-nic
    kind: node
    layer: physical
    identity: [mac]
    attributes:
      - {name: mac}
  - name: lab-port
    kind: link
    layer: physical
    identity: [label]
    attributes:
      - {name: label}
`

const (
	mapSource    = "person:alice"
	importSource = "importer:iproute2"
)

func outdatedGraph(t *testing.T) (*graph.Graph, *types.Registry) {
	t.Helper()
	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(outdatedTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(reg)
	if err := g.AddNode(graph.Node{ID: "box1", Type: "lab-box", Layer: graph.Physical},
		graph.AttrValue{Name: "serial", State: graph.Intended, Value: "S1", Source: mapSource},
		graph.AttrValue{Name: "hostname", State: graph.Intended, Value: "core1", Source: mapSource}); err != nil {
		t.Fatal(err)
	}
	return g, reg
}

func outdatedFragment() importer.Fragment {
	val := func(state graph.State, name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: state, Value: value, Source: importSource}
	}
	return importer.Fragment{
		Nodes: []importer.NodeEntry{
			{Node: graph.Node{ID: "f-box", Type: "lab-box", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				val(graph.Intended, "serial", "S1"),
				val(graph.Intended, "hostname", "core2"),
			}},
			{Node: graph.Node{ID: "f-nic", Type: "lab-nic", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				val(graph.Observed, "mac", "M1"),
			}},
		},
		Links: []importer.LinkEntry{
			{Link: graph.Link{ID: "f-port", Type: "lab-port", Layer: graph.Physical, A: "f-box", B: "f-nic"},
				Attrs: []graph.AttrValue{val(graph.Observed, "label", "P-1")}},
		},
	}
}

// graphState renders every element and value of the graph, timestamps
// included, so that any change a refused confirmation made would show.
func graphState(g *graph.Graph) string {
	var b strings.Builder
	var ids []graph.ID
	for _, n := range g.Nodes() {
		fmt.Fprintf(&b, "node %+v\n", n)
		ids = append(ids, n.ID)
	}
	for _, l := range g.Links() {
		fmt.Fprintf(&b, "link %+v\n", l)
		ids = append(ids, l.ID)
	}
	for _, id := range ids {
		for _, name := range []string{"serial", "hostname", "mac", "label"} {
			for _, s := range []graph.State{graph.Intended, graph.Observed} {
				if v, ok := g.Attr(id, s, name); ok {
					fmt.Fprintf(&b, "attr %s %s %s %+v\n", id, s, name, v)
				}
			}
		}
	}
	return b.String()
}

func TestOutdatedPreviewConfirmationIsRefused(t *testing.T) {
	req.Verifies(t, "NETMAP-R86")

	for name, change := range map[string]func(*graph.Graph) error{
		"a value the preview shows as old was changed": func(g *graph.Graph) error {
			return g.SetAttr("box1", graph.Intended, "hostname", "core3", mapSource)
		},
		"the value the import sets is set already": func(g *graph.Graph) error {
			return g.SetAttr("box1", graph.Intended, "hostname", "core2", importSource)
		},
		"an element the import adds now matches an existing one": func(g *graph.Graph) error {
			return g.AddNode(graph.Node{ID: "nic1", Type: "lab-nic", Layer: graph.Physical},
				graph.AttrValue{Name: "mac", State: graph.Intended, Value: "M1", Source: mapSource})
		},
		"the ID the import would give a new element is taken": func(g *graph.Graph) error {
			return g.AddNode(graph.Node{ID: "lab-nic:M1", Type: "lab-nic", Layer: graph.Physical},
				graph.AttrValue{Name: "mac", State: graph.Intended, Value: "M9", Source: mapSource})
		},
	} {
		t.Run(name, func(t *testing.T) {
			g, reg := outdatedGraph(t)
			p := merge.NewPending(g, reg)
			shown, err := p.Stage(outdatedFragment(), importSource)
			if err != nil {
				t.Fatal(err)
			}
			if err := change(g); err != nil {
				t.Fatal(err)
			}
			before := graphState(g)

			if err := p.Confirm(shown.ID); !errors.Is(err, merge.ErrPreviewOutdated) {
				t.Fatalf("Confirm: err = %v; want ErrPreviewOutdated", err)
			}
			if after := graphState(g); after != before {
				t.Fatalf("refused confirmation changed the graph:\nbefore:\n%s\nafter:\n%s", before, after)
			}
			if _, err := p.Get(shown.ID); !errors.Is(err, merge.ErrUnknownImport) {
				t.Errorf("Get after the refusal: err = %v; want ErrUnknownImport", err)
			}
			if err := p.Confirm(shown.ID); !errors.Is(err, merge.ErrUnknownImport) {
				t.Errorf("second Confirm: err = %v; want ErrUnknownImport", err)
			}

			fresh, err := p.Stage(outdatedFragment(), importSource)
			if err != nil {
				t.Fatalf("staging a fresh preview: %v", err)
			}
			if reflect.DeepEqual(fresh.Preview, shown.Preview) {
				t.Errorf("fresh preview equals the outdated one: %+v", fresh.Preview)
			}
			if err := p.Confirm(fresh.ID); err != nil {
				t.Fatalf("Confirm of the fresh preview: %v", err)
			}
		})
	}

	t.Run("a change the preview does not show is no reason to refuse", func(t *testing.T) {
		g, reg := outdatedGraph(t)
		p := merge.NewPending(g, reg)
		shown, err := p.Stage(outdatedFragment(), importSource)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.AddNode(graph.Node{ID: "box2", Type: "lab-box", Layer: graph.Physical},
			graph.AttrValue{Name: "serial", State: graph.Intended, Value: "S2", Source: mapSource}); err != nil {
			t.Fatal(err)
		}
		if err := p.Confirm(shown.ID); err != nil {
			t.Fatalf("Confirm: %v", err)
		}
		if v, ok := g.Attr("box1", graph.Intended, "hostname"); !ok || v.Value != "core2" {
			t.Errorf("hostname of box1 = %+v, %v; want core2", v, ok)
		}
	})
}
