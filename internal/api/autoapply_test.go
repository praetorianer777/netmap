package api

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
)

const (
	twoNICs = `network:
  version: 2
  ethernets:
    eth0:
      addresses: [10.0.0.21/24]
    eth1: {}
`
	oneNIC = `network:
  version: 2
  ethernets:
    eth0:
      addresses: [10.0.0.21/24]
`
)

func TestTrustedSourceAppliesWithoutConfirmation(t *testing.T) {
	req.Verifies(t, "NETMAP-R128")

	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	nodeIDs := func() []graph.ID {
		var g graphJSON
		c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
		var ids []graph.ID
		for _, n := range g.Nodes {
			ids = append(ids, n.ID)
		}
		return ids
	}

	var marked autoApplyJSON
	c.do(http.MethodGet, "/auto-apply", "", http.StatusOK, &marked)
	if len(marked.Sources) != 0 {
		t.Fatalf("auto-apply sources at start = %v; want none", marked.Sources)
	}
	c.do(http.MethodPut, "/auto-apply", `{}`, http.StatusBadRequest, nil)
	c.do(http.MethodPut, "/auto-apply", `{"sources": [" "]}`, http.StatusBadRequest, nil)
	c.do(http.MethodPut, "/auto-apply", `{"sources": ["netplan:web01"]}`, http.StatusNoContent, nil)
	c.do(http.MethodGet, "/auto-apply", "", http.StatusOK, &marked)
	if !slices.Equal(marked.Sources, []string{"netplan:web01"}) {
		t.Fatalf("auto-apply sources = %v; want [netplan:web01]", marked.Sources)
	}

	start := time.Now()
	var first importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", twoNICs, http.StatusOK, &first)
	if !first.Applied || len(first.Preview.Nodes) == 0 {
		t.Fatalf("import from the marked source = applied %v with %d preview nodes; want applied with its changes", first.Applied, len(first.Preview.Nodes))
	}
	afterFirst := nodeIDs()
	if len(afterFirst) != len(first.Preview.Nodes) {
		t.Errorf("graph holds %v after the automatic import; want the %d nodes it listed", afterFirst, len(first.Preview.Nodes))
	}
	c.do(http.MethodGet, "/imports/"+first.ID, "", http.StatusNotFound, nil)

	var second importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", oneNIC, http.StatusOK, &second)
	var removed []graph.ID
	for _, n := range second.Preview.Nodes {
		if n.Action == merge.Remove {
			removed = append(removed, n.ID)
		}
	}
	if !second.Applied || len(removed) == 0 {
		t.Fatalf("second import = applied %v, removes %v; want it applied with eth1 removed", second.Applied, removed)
	}
	afterSecond := nodeIDs()
	for _, id := range removed {
		if slices.Contains(afterSecond, id) {
			t.Errorf("node %q still in the graph after the automatic re-import removed it", id)
		}
	}

	var changes changesJSON
	c.do(http.MethodGet, "/changes?"+url.Values{"from": {start.Add(-time.Second).Format(time.RFC3339Nano)}, "to": {time.Now().Add(time.Second).Format(time.RFC3339Nano)}}.Encode(), "", http.StatusOK, &changes)
	var added, gone int
	for _, ch := range changes.Changes {
		switch {
		case ch.Kind == graph.Added && ch.Subject == graph.SubjectNode:
			added++
			if ch.Source != "netplan:web01" {
				t.Errorf("change %+v recorded with source %q; want netplan:web01", ch, ch.Source)
			}
		case ch.Kind == graph.Removed && ch.Subject == graph.SubjectNode:
			gone++
		}
	}
	if added != len(afterFirst) || gone != len(removed) {
		t.Errorf("change history lists %d added and %d removed nodes; want %d and %d", added, gone, len(afterFirst), len(removed))
	}

	var other importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web02&host=web02", twoNICs, http.StatusCreated, &other)
	if other.Applied {
		t.Error("import from an unmarked source applied without confirmation")
	}
	if got := nodeIDs(); !slices.Equal(got, afterSecond) {
		t.Errorf("graph changed to %v before the unmarked import was confirmed; want %v", got, afterSecond)
	}
	c.do(http.MethodPost, "/imports/"+other.ID+"/confirm", "", http.StatusNoContent, nil)

	c.do(http.MethodPut, "/auto-apply", `{"sources": []}`, http.StatusNoContent, nil)
	var again importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", twoNICs, http.StatusCreated, &again)
	if again.Applied {
		t.Error("import applied after the source was unmarked")
	}

	c.do(http.MethodPut, "/auto-apply", `{"sources": ["importer:netplan:web03:config/01-netcfg.yaml"]}`, http.StatusNoContent, nil)
	var web03, web04 importJSON
	c.send(multipartRequest(t, "/imports", formPart{name: "file", fileName: "01-netcfg.yaml", value: twoNICs}, formPart{name: "host", value: "web03"}), http.StatusOK, &web03)
	if !web03.Applied || web03.Source != "importer:netplan:web03:config/01-netcfg.yaml" {
		t.Errorf("upload for web03 = applied %v from %q; want applied from the marked importer:netplan:web03:config/01-netcfg.yaml", web03.Applied, web03.Source)
	}
	c.send(multipartRequest(t, "/imports", formPart{name: "file", fileName: "01-netcfg.yaml", value: twoNICs}, formPart{name: "host", value: "web04"}), http.StatusCreated, &web04)
	if web04.Applied {
		t.Error("upload for web04 under the file name of web03's applied without confirmation")
	}
}
