package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestElementIDWithSlashIsAddressable(t *testing.T) {
	req.Verifies(t, "NETMAP-R93")

	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", readFile(t, "../importer/netplan/testdata/web01.yaml"), http.StatusCreated, &imp)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	c.do(http.MethodPost, "/imports?source=lldpd:web01&host=web01", readFile(t, "../importer/lldpd/testdata/single.json"), http.StatusCreated, &imp)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)

	var node, percentNode, link graph.ID
	for _, n := range g.Nodes {
		switch id := string(n.ID); {
		case node == "" && strings.Contains(id, "/") && !strings.Contains(id, "%"):
			node = n.ID
		case percentNode == "" && strings.Contains(id, "/") && strings.Contains(id, "%"):
			percentNode = n.ID
		}
	}
	for _, l := range g.Links {
		if link == "" && strings.Contains(string(l.ID), "/") {
			link = l.ID
		}
	}
	if node == "" || percentNode == "" || link == "" {
		t.Fatalf("the imports gave no node, no node with a %% or no link with a slash in its ID: %+v", g)
	}
	escaped := func(id graph.ID) string {
		e := url.PathEscape(string(id))
		if !strings.Contains(e, "%2F") {
			t.Fatalf("escaped ID %q holds no %%2F", e)
		}
		return e
	}

	var n nodeJSON
	c.do(http.MethodGet, "/nodes/"+escaped(node), "", http.StatusOK, &n)
	if n.ID != node {
		t.Errorf("GET nodes/%s = node %q, want %q", escaped(node), n.ID, node)
	}
	c.do(http.MethodGet, "/nodes/"+escaped(percentNode), "", http.StatusOK, &n)
	if n.ID != percentNode {
		t.Errorf("GET nodes/%s = node %q, want %q", escaped(percentNode), n.ID, percentNode)
	}
	var l linkJSON
	c.do(http.MethodGet, "/links/"+escaped(link), "", http.StatusOK, &l)
	if l.ID != link {
		t.Errorf("GET links/%s = link %q, want %q", escaped(link), l.ID, link)
	}

	srv := httptest.NewServer(s)
	defer srv.Close()
	for _, tc := range []struct {
		path string
		id   graph.ID
	}{{"/nodes/", node}, {"/nodes/", percentNode}, {"/links/", link}} {
		resp, err := http.Get(srv.URL + Prefix + tc.path + escaped(tc.id))
		if err != nil {
			t.Fatal(err)
		}
		var got nodeJSON
		err = json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || got.ID != tc.id {
			t.Errorf("GET %s%s over HTTP = %d %q (%v), want 200 %q", tc.path, escaped(tc.id), resp.StatusCode, got.ID, err, tc.id)
		}
	}
}
