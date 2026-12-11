package merge_test

import (
	"encoding/json"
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

const previewTypes = `
types:
  - name: router
    kind: node
    layer: physical
    identity: [serial]
    attributes:
      - {name: serial}
      - {name: hostname}
      - {name: os-version}
  - name: interface
    kind: node
    layer: physical
    identity: [mac]
    attributes:
      - {name: mac}
      - {name: name}
  - name: port
    kind: link
    layer: physical
    identity: [label]
    attributes:
      - {name: label}
`

const (
	sourceA = "importer:netplan"
	sourceB = "importer:iproute2"
)

var previewAttrs = []string{"serial", "hostname", "os-version", "mac", "name", "label"}

// snapshot renders everything the graph exposes, value timestamps
// included, so that any stored change, even of a value to itself, shows.
func snapshot(g *graph.Graph) string {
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
					fmt.Fprintf(&b, "attr %s %s %s %+v\n", id, s, name, v)
				}
			}
		}
		fmt.Fprintf(&b, "rides %s %v\n", id, g.RidesOver(id))
	}
	return b.String()
}

func TestImportPreview(t *testing.T) {
	req.Verifies(t, "NETMAP-R21")

	reg, err := types.Load(fstest.MapFS{"types.yaml": {Data: []byte(previewTypes)}})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(reg)
	sv := func(state graph.State, name, value, source string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: state, Value: value, Source: source}
	}
	if err := g.AddNode(graph.Node{ID: "r1", Type: "router", Layer: graph.Physical},
		sv(graph.Intended, "serial", "S1", sourceA), sv(graph.Intended, "hostname", "core1", sourceA)); err != nil {
		t.Fatal(err)
	}
	if err := g.AddNode(graph.Node{ID: "i1", Type: "interface", Layer: graph.Physical},
		sv(graph.Intended, "mac", "M1", sourceA), sv(graph.Intended, "name", "eth0", sourceA)); err != nil {
		t.Fatal(err)
	}

	frag := importer.Fragment{
		Nodes: []importer.NodeEntry{
			{Node: graph.Node{ID: "f-router", Type: "router", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				sv(graph.Intended, "serial", "S1", sourceA),
				sv(graph.Intended, "hostname", "core2", sourceB),
				sv(graph.Observed, "os-version", "7.1", sourceB),
			}},
			{Node: graph.Node{ID: "f-eth0", Type: "interface", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				sv(graph.Intended, "mac", "M1", sourceA),
				sv(graph.Intended, "name", "eth0", sourceB),
			}},
			{Node: graph.Node{ID: "f-eth1", Type: "interface", Layer: graph.Physical}, Attrs: []graph.AttrValue{
				sv(graph.Observed, "name", "eth1", sourceB),
				sv(graph.Observed, "mac", "M2", sourceB),
			}},
		},
		Links: []importer.LinkEntry{
			{Link: graph.Link{ID: "f-port", Type: "port", Layer: graph.Physical, A: "f-router", B: "f-eth1"},
				Attrs: []graph.AttrValue{sv(graph.Observed, "label", "P-2", sourceB)}},
		},
		RidesOver: []importer.RidesOver{{Upper: "f-port", Lower: "f-eth1"}},
	}

	before := snapshot(g)
	p, err := merge.Compute(g, reg, frag)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	got := p.Preview(g)
	if after := snapshot(g); after != before {
		t.Fatalf("graph changed by Compute or Preview:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	old := func(value, source string) *merge.SourcedValue {
		return &merge.SourcedValue{Value: value, Source: source}
	}
	want := merge.Preview{
		Nodes: []merge.ElementPreview{
			{Action: merge.Change, ID: "i1", From: "f-eth0", Type: "interface", Layer: graph.Physical, MatchedBy: []string{"mac"}, Values: []merge.ValuePreview{
				{Action: merge.ChangeSource, Name: "name", State: graph.Intended, Old: old("eth0", sourceA), New: old("eth0", sourceB)},
			}},
			{Action: merge.Add, ID: "interface:M2", From: "f-eth1", Type: "interface", Layer: graph.Physical, Values: []merge.ValuePreview{
				{Action: merge.Add, Name: "mac", State: graph.Observed, New: old("M2", sourceB)},
				{Action: merge.Add, Name: "name", State: graph.Observed, New: old("eth1", sourceB)},
			}},
			{Action: merge.Change, ID: "r1", From: "f-router", Type: "router", Layer: graph.Physical, MatchedBy: []string{"serial"}, Values: []merge.ValuePreview{
				{Action: merge.Change, Name: "hostname", State: graph.Intended, Old: old("core1", sourceA), New: old("core2", sourceB)},
				{Action: merge.Add, Name: "os-version", State: graph.Observed, New: old("7.1", sourceB)},
			}},
		},
		Links: []merge.ElementPreview{
			{Action: merge.Add, ID: "port:P-2", From: "f-port", Type: "port", Layer: graph.Physical, A: "r1", B: "interface:M2", Values: []merge.ValuePreview{
				{Action: merge.Add, Name: "label", State: graph.Observed, New: old("P-2", sourceB)},
			}},
		},
		RidesOver: []merge.RidesOverPreview{{Action: merge.Add, Upper: "port:P-2", Lower: "interface:M2"}},
	}
	if !reflect.DeepEqual(got, want) {
		gj, _ := json.MarshalIndent(got, "", "  ")
		wj, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("Preview =\n%s\nwant\n%s", gj, wj)
	}

	t.Run("renders as JSON", func(t *testing.T) {
		b, err := json.Marshal(got.Nodes[2].Values[0])
		if err != nil {
			t.Fatal(err)
		}
		const wantJSON = `{"action":"change","name":"hostname","state":"intended",` +
			`"old":{"value":"core1","source":"importer:netplan"},"new":{"value":"core2","source":"importer:iproute2"}}`
		if string(b) != wantJSON {
			t.Errorf("JSON = %s; want %s", b, wantJSON)
		}
	})

	t.Run("matches what Apply does", func(t *testing.T) {
		if err := merge.Apply(g, p); err != nil {
			t.Fatal(err)
		}
		wantAttr(t, g, "r1", graph.Intended, "hostname", "core2", sourceB)
		wantAttr(t, g, "i1", graph.Intended, "name", "eth0", sourceB)
		wantAttr(t, g, "r1", graph.Intended, "serial", "S1", sourceA)
		again, err := merge.Compute(g, reg, frag)
		if err != nil {
			t.Fatal(err)
		}
		if pv := again.Preview(g); !pv.Empty() {
			t.Errorf("preview after applying = %+v; want empty", pv)
		}
	})
}
