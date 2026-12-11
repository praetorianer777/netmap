package api

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestImportNamesNetwork(t *testing.T) {
	req.Verifies(t, "NETMAP-R137")

	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	sample := readFile(t, "../importer/netplan/testdata/web01.yaml")
	importAndConfirm := func(r *http.Request) {
		t.Helper()
		var imp importJSON
		c.send(r, http.StatusCreated, &imp)
		c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	}

	// Each import names its own source: the source derived from importer,
	// host and kind would be the same for all three, and a re-import
	// removes what its source no longer reports (NETMAP-R127).
	importAndConfirm(urlencodedRequest("/imports?network=ignored", url.Values{"text": {sample}, "host": {"web01"}, "network": {" site-a "}, "source": {"site-a:web01"}}))
	importAndConfirm(multipartRequest(t, "/imports?host=web01&network=site-b&source=site-b:web01", formPart{name: "text", value: sample}))
	importAndConfirm(multipartRequest(t, "/imports?host=web01&source=default:web01", formPart{name: "text", value: sample}, formPart{name: "network", value: "  "}))

	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	networks := map[string][]string{}
	for _, n := range g.Nodes {
		if n.Type != "ip-address" && n.Type != "ip-subnet" {
			continue
		}
		var addr, network string
		for _, a := range n.Attrs {
			switch a.Name {
			case "address", "prefix":
				if addr == "" || a.Name == "address" {
					addr = a.Value
				}
			case "network":
				network = a.Value
			}
		}
		if network == "" {
			t.Errorf("%s %q has no network", n.Type, n.ID)
		}
		networks[n.Type+" "+addr] = append(networks[n.Type+" "+addr], network)
	}
	if len(networks) == 0 {
		t.Fatal("graph holds no IP addresses or subnets")
	}
	for k, got := range networks {
		slices.Sort(got)
		if want := []string{"default", "site-a", "site-b"}; !slices.Equal(got, want) {
			t.Errorf("%s is in networks %v, want one node each in %v", k, got, want)
		}
	}
}
