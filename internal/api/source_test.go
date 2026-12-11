package api

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestGraphAndChangesReturnSources(t *testing.T) {
	req.Verifies(t, "NETMAP-R105")

	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	start := time.Now().Add(-time.Second)

	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", readFile(t, "../importer/netplan/testdata/web01.yaml"), http.StatusCreated, &imp)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	var region locationJSON
	c.do(http.MethodPost, "/locations", `{"name":"Europe","level":"region"}`, http.StatusCreated, &region)
	if region.Source != LocalUser {
		t.Errorf("created location source = %q, want %q", region.Source, LocalUser)
	}

	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes) == 0 {
		t.Fatal("graph holds no nodes after the import")
	}
	rides := 0
	for _, n := range g.Nodes {
		if n.Source != "netplan:web01" {
			t.Errorf("node %s source = %q, want netplan:web01", n.ID, n.Source)
		}
		if len(n.RidesOverSources) != len(n.RidesOver) {
			t.Errorf("node %s rides over %v with sources %v, want one source each", n.ID, n.RidesOver, n.RidesOverSources)
		}
		for _, lower := range n.RidesOver {
			rides++
			if src := n.RidesOverSources[lower]; src != "netplan:web01" {
				t.Errorf("%s over %s source = %q, want netplan:web01", n.ID, lower, src)
			}
		}
	}
	if rides == 0 {
		t.Fatal("the import added no rides-over relation; the test needs one")
	}

	id := g.Nodes[0].ID
	var placed nodeJSON
	c.do(http.MethodPut, "/nodes/"+url.PathEscape(string(id))+"/location", `{"location":"`+string(region.ID)+`"}`, http.StatusOK, &placed)
	if placed.LocationSource != LocalUser {
		t.Errorf("placed node location source = %q, want %q", placed.LocationSource, LocalUser)
	}

	var ch changesJSON
	q := url.Values{"from": {start.Format(time.RFC3339Nano)}, "to": {time.Now().Add(time.Second).Format(time.RFC3339Nano)}}
	c.do(http.MethodGet, "/changes?"+q.Encode(), "", http.StatusOK, &ch)
	seen := map[string]bool{}
	for _, change := range ch.Changes {
		want := "netplan:web01"
		if change.Subject == "location" || change.Subject == "placement" {
			want = LocalUser
		}
		if change.Source != want {
			t.Errorf("change %+v, want source %q", change, want)
		}
		seen[string(change.Subject)] = true
	}
	for _, subject := range []string{"node", "rides-over", "value", "location", "placement"} {
		if !seen[subject] {
			t.Errorf("changes list no %s; want every kind of addition with its source", subject)
		}
	}
}
