package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
)

func TestLocations(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	var empty locationsJSON
	c.do(http.MethodGet, "/locations", "", http.StatusOK, &empty)
	if empty.Locations == nil || len(empty.Locations) != 0 {
		t.Errorf("GET locations on an empty graph = %+v, want an empty list", empty)
	}

	for _, loc := range []graph.Location{
		{ID: "eu", Level: graph.Region},
		{ID: "fra1", Level: graph.Site, Parent: "eu"},
		{ID: "fra1-b1", Level: graph.Building, Parent: "fra1"},
		{ID: "fra1-b1-r1", Level: graph.Room, Parent: "fra1-b1"},
		{ID: "rack-a", Level: graph.Rack, Parent: "fra1-b1-r1"},
	} {
		if err := s.g.AddLocation(loc); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []graph.ID{"sw1", "sw2"} {
		err := s.g.AddNode(graph.Node{ID: id, Type: "switch", Layer: graph.Physical},
			graph.AttrValue{Name: "hostname", State: graph.Observed, Value: string(id), Source: "test"})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.g.Place("sw1", "rack-a"); err != nil {
		t.Fatal(err)
	}

	var got locationsJSON
	c.do(http.MethodGet, "/locations", "", http.StatusOK, &got)
	want := []locationJSON{
		{"eu", graph.Region, ""},
		{"fra1", graph.Site, "eu"},
		{"fra1-b1", graph.Building, "fra1"},
		{"fra1-b1-r1", graph.Room, "fra1-b1"},
		{"rack-a", graph.Rack, "fra1-b1-r1"},
	}
	if !slices.Equal(got.Locations, want) {
		t.Errorf("GET locations = %+v, want %+v", got.Locations, want)
	}

	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	placed := map[graph.ID]graph.ID{}
	for _, n := range g.Nodes {
		placed[n.ID] = n.Location
	}
	if placed["sw1"] != "rack-a" || placed["sw2"] != "" {
		t.Errorf("GET graph locations = %v, want sw1 in rack-a and sw2 placed nowhere", placed)
	}
	var n nodeJSON
	c.do(http.MethodGet, "/nodes/sw1", "", http.StatusOK, &n)
	if n.Location != "rack-a" {
		t.Errorf("GET nodes/sw1 location = %q, want rack-a", n.Location)
	}
}
