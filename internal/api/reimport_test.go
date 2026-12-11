package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestReimportOfOneHostKeepsOtherHosts(t *testing.T) {
	req.Verifies(t, "NETMAP-R127")

	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	link := readFile(t, "../importer/iproute2/testdata/web01-link.json")
	var entries []json.RawMessage
	if err := json.Unmarshal([]byte(link), &entries); err != nil {
		t.Fatal(err)
	}
	fewer, err := json.Marshal(entries[:len(entries)-1])
	if err != nil {
		t.Fatal(err)
	}

	importAndConfirm := func(input, host string) importJSON {
		t.Helper()
		var imp importJSON
		c.send(multipartRequest(t, "/imports", formPart{name: "file", fileName: "ip.json", value: input}, formPart{name: "host", value: host}), http.StatusCreated, &imp)
		c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
		return imp
	}
	interfaces := func() map[string]bool {
		t.Helper()
		var g graphJSON
		c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
		out := map[string]bool{}
		for _, n := range g.Nodes {
			var device, name string
			for _, a := range n.Attrs {
				switch a.Name {
				case "device":
					device = a.Value
				case "name":
					name = a.Value
				}
			}
			if n.Type != "server" && device != "" {
				out[device+"/"+name] = true
			}
		}
		return out
	}

	importAndConfirm(link, "web01")
	importAndConfirm(link, "db01")
	before := interfaces()
	if !before["web01/vxlan42"] || !before["db01/vxlan42"] {
		t.Fatalf("interfaces after importing both hosts = %v, want vxlan42 of web01 and db01", before)
	}

	again := importAndConfirm(string(fewer), "web01")
	removed := 0
	for _, n := range again.Preview.Nodes {
		if n.Action == "remove" {
			removed++
		}
	}
	if removed == 0 {
		t.Errorf("preview of web01 without vxlan42 removes nothing; want its vxlan42 removed")
	}
	after := interfaces()
	if after["web01/vxlan42"] {
		t.Error("vxlan42 of web01 still in the graph after web01 no longer reports it")
	}
	for k := range before {
		if k != "web01/vxlan42" && !after[k] {
			t.Errorf("interface %s removed by the re-import of web01 under the same file name; want it kept", k)
		}
	}
}
