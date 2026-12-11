package merge_test

import (
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
)

const (
	cluster = "cluster:k1"
	snmpJob = "collector:snmp"
)

func clusterRouter(serial string) importer.NodeEntry {
	return importer.NodeEntry{
		Node:  graph.Node{ID: graph.ID("f-" + serial), Type: "router", Layer: graph.Physical},
		Attrs: []graph.AttrValue{{Name: "serial", State: graph.Observed, Value: serial, Source: cluster}},
	}
}

func clusterCable(label, a, b string) importer.LinkEntry {
	return importer.LinkEntry{
		Link:  graph.Link{ID: graph.ID("f-" + label), Type: "cable", Layer: graph.Physical, A: graph.ID("f-" + a), B: graph.ID("f-" + b)},
		Attrs: []graph.AttrValue{{Name: "label", State: graph.Observed, Value: label, Source: cluster}},
	}
}

func stageConfirm(t *testing.T, p *merge.Pending, frag importer.Fragment, source string) merge.Staged {
	t.Helper()
	s, err := p.Stage(frag, source)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if err := p.Confirm(s.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	return s
}

func removedIn(pv merge.Preview) (nodes, links []graph.ID, rides []string) {
	for _, n := range pv.Nodes {
		if n.Action == merge.Remove {
			nodes = append(nodes, n.ID)
		}
	}
	for _, l := range pv.Links {
		if l.Action == merge.Remove {
			links = append(links, l.ID)
		}
	}
	for _, r := range pv.RidesOver {
		if r.Action == merge.Remove {
			rides = append(rides, string(r.Upper)+" over "+string(r.Lower))
		}
	}
	return nodes, links, rides
}

func TestReimportRemovesWhatSourceNoLongerReports(t *testing.T) {
	req.Verifies(t, "NETMAP-R127")

	g := graph.New(registry(t))
	p := merge.NewPending(g, registry(t))
	first := importer.Fragment{
		Nodes: []importer.NodeEntry{
			clusterRouter("S1"), clusterRouter("S2"), clusterRouter("S3"), clusterRouter("S4"),
			clusterRouter("S5"), clusterRouter("S6"), clusterRouter("S7"), clusterRouter("S8"),
		},
		Links:     []importer.LinkEntry{clusterCable("C1", "S1", "S2")},
		RidesOver: []importer.RidesOver{{Upper: "f-S7", Lower: "f-S1"}},
	}
	stageConfirm(t, p, first, cluster)

	if err := g.SetAttr("router:S4", graph.Observed, "hostname", "edge4", snmpJob); err != nil {
		t.Fatal(err)
	}
	if err := g.AddLocation(graph.Location{ID: "eu", Level: graph.Region}); err != nil {
		t.Fatal(err)
	}
	if err := g.Place("router:S5", "eu", "user:alice"); err != nil {
		t.Fatal(err)
	}
	if err := g.AddLink(graph.Link{ID: "c3", Type: "cable", Layer: graph.Physical, A: "router:S6", B: "router:S1", Source: snmpJob},
		graph.AttrValue{Name: "label", State: graph.Observed, Value: "C3", Source: snmpJob}); err != nil {
		t.Fatal(err)
	}
	if err := g.AddRidesOver("router:S8", "router:S2", snmpJob); err != nil {
		t.Fatal(err)
	}

	t.Run("another source removes nothing of the cluster", func(t *testing.T) {
		s, err := p.Stage(importer.Fragment{Nodes: []importer.NodeEntry{{
			Node:  graph.Node{ID: "x", Type: "router", Layer: graph.Physical},
			Attrs: []graph.AttrValue{{Name: "serial", State: graph.Observed, Value: "S1", Source: "importer:other"}},
		}}}, "importer:other")
		if err != nil {
			t.Fatal(err)
		}
		if nodes, links, rides := removedIn(s.Preview); len(nodes)+len(links)+len(rides) > 0 {
			t.Errorf("import from another source removes nodes %v, links %v, relations %v; want nothing", nodes, links, rides)
		}
		if err := p.Discard(s.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("same input again removes nothing", func(t *testing.T) {
		s, err := p.Stage(first, cluster)
		if err != nil {
			t.Fatal(err)
		}
		if !s.Preview.Empty() {
			t.Errorf("preview of the unchanged input = %+v; want empty", s.Preview)
		}
		if err := p.Discard(s.ID); err != nil {
			t.Fatal(err)
		}
	})

	s := stageConfirm(t, p, importer.Fragment{Nodes: []importer.NodeEntry{clusterRouter("S1"), clusterRouter("S2")}}, cluster)

	nodes, links, rides := removedIn(s.Preview)
	if want := []graph.ID{"router:S3", "router:S7"}; !slices.Equal(nodes, want) {
		t.Errorf("preview removes nodes %v; want %v", nodes, want)
	}
	if want := []graph.ID{"cable:C1"}; !slices.Equal(links, want) {
		t.Errorf("preview removes links %v; want %v", links, want)
	}
	if want := []string{"router:S7 over router:S1"}; !slices.Equal(rides, want) {
		t.Errorf("preview removes relations %v; want %v", rides, want)
	}
	for _, n := range s.Preview.Nodes {
		if n.ID == "router:S3" && (len(n.Values) != 1 || n.Values[0].Old == nil || n.Values[0].Old.Value != "S3" || n.Values[0].New != nil) {
			t.Errorf("preview of removed router:S3 values = %+v; want its serial S3 as old value", n.Values)
		}
	}

	for _, id := range []graph.ID{"router:S3", "router:S7"} {
		if _, ok := g.Node(id); ok {
			t.Errorf("node %q still in the graph; want it removed", id)
		}
	}
	if _, ok := g.Link("cable:C1"); ok {
		t.Error("link cable:C1 still in the graph; want it removed")
	}
	for id, why := range map[graph.ID]string{
		"router:S1": "the import reports it",
		"router:S2": "the import reports it",
		"router:S4": "another source set a value",
		"router:S5": "a user placed it",
		"router:S6": "a link of another source ends at it",
		"router:S8": "another source recorded its rides-over relation",
	} {
		if _, ok := g.Node(id); !ok {
			t.Errorf("node %q removed; want it kept because %s", id, why)
		}
	}
	if _, ok := g.Link("c3"); !ok {
		t.Error("link c3 of another source removed")
	}
	if src, ok := g.RidesOverSource("router:S8", "router:S2"); !ok || src != snmpJob {
		t.Error("rides-over relation of another source removed")
	}
}
