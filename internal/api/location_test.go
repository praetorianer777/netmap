package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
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
	if err := s.g.Place("sw1", "rack-a", "user:test"); err != nil {
		t.Fatal(err)
	}

	var got locationsJSON
	c.do(http.MethodGet, "/locations", "", http.StatusOK, &got)
	want := []locationJSON{
		{"eu", "", graph.Region, "", graph.UnknownSource},
		{"fra1", "", graph.Site, "eu", graph.UnknownSource},
		{"fra1-b1", "", graph.Building, "fra1", graph.UnknownSource},
		{"fra1-b1-r1", "", graph.Room, "fra1-b1", graph.UnknownSource},
		{"rack-a", "", graph.Rack, "fra1-b1-r1", graph.UnknownSource},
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

func TestCreateLocationAndPlaceNode(t *testing.T) {
	req.Verifies(t, "NETMAP-R104")

	live := openTypes(t)
	g := graph.New(live)
	var saved int
	s := NewForGraph(g, live, importer.Default(), func() error { saved++; return nil })
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	for _, id := range []graph.ID{"sw1", "sw2"} {
		if err := g.AddNode(graph.Node{ID: id, Type: "switch", Layer: graph.Physical},
			graph.AttrValue{Name: "hostname", State: graph.Observed, Value: string(id), Source: "test"}); err != nil {
			t.Fatal(err)
		}
	}

	var eu, fra, b1, b1again locationJSON
	c.do(http.MethodPost, "/locations", `{"name":"Europe","level":"region"}`, http.StatusCreated, &eu)
	c.do(http.MethodPost, "/locations", `{"name":" Frankfurt 1 ","level":"site","parent":"europe"}`, http.StatusCreated, &fra)
	c.do(http.MethodPost, "/locations", `{"name":"Building 1","level":"building","parent":"frankfurt-1"}`, http.StatusCreated, &b1)
	c.do(http.MethodPost, "/locations", `{"name":"Building 1","level":"building","parent":"frankfurt-1"}`, http.StatusCreated, &b1again)
	wantCreated := []locationJSON{
		{"europe", "Europe", graph.Region, "", LocalUser},
		{"frankfurt-1", "Frankfurt 1", graph.Site, "europe", LocalUser},
		{"building-1", "Building 1", graph.Building, "frankfurt-1", LocalUser},
		{"building-1-2", "Building 1", graph.Building, "frankfurt-1", LocalUser},
	}
	if got := []locationJSON{eu, fra, b1, b1again}; !slices.Equal(got, wantCreated) {
		t.Errorf("created locations = %+v, want %+v", got, wantCreated)
	}

	var n nodeJSON
	c.do(http.MethodPut, "/nodes/sw1/location", `{"location":"building-1"}`, http.StatusOK, &n)
	if n.ID != "sw1" || n.Location != "building-1" || n.LocationSource != LocalUser {
		t.Errorf("PUT nodes/sw1/location = %+v, want sw1 in building-1, placed by %s", n, LocalUser)
	}
	c.do(http.MethodPut, "/nodes/sw1/location", `{"location":"building-1-2"}`, http.StatusOK, &n)
	if saved != 6 {
		t.Errorf("saved %d times, want once per created location and placement (6)", saved)
	}

	var all locationsJSON
	c.do(http.MethodGet, "/locations", "", http.StatusOK, &all)
	want := []locationJSON{wantCreated[2], wantCreated[3], wantCreated[0], wantCreated[1]}
	if !slices.Equal(all.Locations, want) {
		t.Errorf("GET locations = %+v, want %+v", all.Locations, want)
	}
	c.do(http.MethodGet, "/nodes/sw1", "", http.StatusOK, &n)
	if n.Location != "building-1-2" {
		t.Errorf("GET nodes/sw1 location = %q, want building-1-2 after the move", n.Location)
	}
	if got := g.NodesIn("building-1"); len(got) != 0 {
		t.Errorf("building-1 still holds %v after the move", got)
	}
	var placements []graph.Change
	for _, ch := range g.Changes(time.Time{}, time.Now().Add(time.Hour)) {
		if ch.Subject == graph.SubjectPlacement {
			placements = append(placements, ch)
		}
	}
	if len(placements) != 2 || placements[1].Kind != graph.Changed || placements[1].Old != "building-1" || placements[1].New != "building-1-2" {
		t.Errorf("placement history = %+v, want the placement and the move", placements)
	}

	for _, tc := range []struct {
		name, method, path, body string
		status                   int
	}{
		{"no name", http.MethodPost, "/locations", `{"level":"region"}`, http.StatusBadRequest},
		{"blank name", http.MethodPost, "/locations", `{"name":"  ","level":"region"}`, http.StatusBadRequest},
		{"unknown level", http.MethodPost, "/locations", `{"name":"x","level":"floor","parent":"building-1"}`, http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/locations", `{"name":"x","level":"region","colour":"red"}`, http.StatusBadRequest},
		{"not JSON", http.MethodPost, "/locations", `region`, http.StatusBadRequest},
		{"unknown parent", http.MethodPost, "/locations", `{"name":"x","level":"site","parent":"atlantis"}`, http.StatusNotFound},
		{"parent two levels up", http.MethodPost, "/locations", `{"name":"x","level":"room","parent":"frankfurt-1"}`, http.StatusConflict},
		{"region with parent", http.MethodPost, "/locations", `{"name":"x","level":"region","parent":"europe"}`, http.StatusConflict},
		{"site without parent", http.MethodPost, "/locations", `{"name":"x","level":"site"}`, http.StatusConflict},
		{"unknown node", http.MethodPut, "/nodes/sw9/location", `{"location":"europe"}`, http.StatusNotFound},
		{"unknown location", http.MethodPut, "/nodes/sw2/location", `{"location":"atlantis"}`, http.StatusNotFound},
		{"no location", http.MethodPut, "/nodes/sw2/location", `{}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := client{t: t, s: s, doc: c.doc}
			var e errorJSON
			c.do(tc.method, tc.path, tc.body, tc.status, &e)
			if e.Error == "" {
				t.Errorf("%s %s answered %d without an error message", tc.method, tc.path, tc.status)
			}
		})
	}
	c.do(http.MethodGet, "/locations", "", http.StatusOK, &all)
	if len(all.Locations) != len(want) {
		t.Errorf("after the refused requests GET locations = %+v, want them unchanged", all.Locations)
	}
	var sw2 nodeJSON
	c.do(http.MethodGet, "/nodes/sw2", "", http.StatusOK, &sw2)
	if sw2.Location != "" || saved != 6 {
		t.Errorf("after the refused requests sw2 is in %q and saved %d times, want placed nowhere and 6 saves", sw2.Location, saved)
	}
}

func TestCreateLocationNotSaved(t *testing.T) {
	live := openTypes(t)
	s := NewForGraph(graph.New(live), live, importer.Default(), func() error { return errors.New("disk full") })
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	var e errorJSON
	c.do(http.MethodPost, "/locations", `{"name":"Europe","level":"region"}`, http.StatusInternalServerError, &e)
	if !strings.Contains(e.Error, "not saved") || !strings.Contains(e.Error, "disk full") {
		t.Errorf("create with a failing save = %q, want it to say the location was not saved and why", e.Error)
	}
}

func TestLocationSlug(t *testing.T) {
	for name, want := range map[string]string{
		"Frankfurt 1":           "frankfurt-1",
		"  Rack A/12 (north)":   "rack-a-12-north",
		"Zürich":                "z-rich",
		"東京":                    "location",
		strings.Repeat("a", 60): strings.Repeat("a", maxSlug),
	} {
		if got := slug(name); got != want {
			t.Errorf("slug(%q) = %q, want %q", name, got, want)
		}
	}
}
