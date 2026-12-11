package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestImportWithoutHostNeedsName(t *testing.T) {
	req.Verifies(t, "NETMAP-R82")

	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	netplanSample := readFile(t, "../importer/netplan/testdata/web01.yaml")

	staged := func() int {
		s.formatsMu.Lock()
		defer s.formatsMu.Unlock()
		return len(s.formats)
	}

	for _, tc := range []struct {
		name string
		r    *http.Request
	}{
		{"raw body", httptest.NewRequest(http.MethodPost, Prefix+"/imports?source=netplan:web01", strings.NewReader(netplanSample))},
		{"blank host", httptest.NewRequest(http.MethodPost, Prefix+"/imports?host=%20%20", strings.NewReader(netplanSample))},
		{"urlencoded", urlencodedRequest("/imports", url.Values{"text": {netplanSample}})},
		{"multipart", multipartRequest(t, "/imports", formPart{name: "file", fileName: "web01.yaml", value: netplanSample})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := client{t: t, s: s, doc: c.doc}
			var e errorJSON
			c.send(tc.r, http.StatusUnprocessableEntity, &e)
			if e.Code != codeHostNeeded || e.Error == "" {
				t.Errorf("error = %+v; want code %s with a message", e, codeHostNeeded)
			}
		})
	}
	if n := staged(); n != 0 {
		t.Fatalf("%d imports staged without a host name; want none", n)
	}
	c.do(http.MethodPost, "/imports?format=netplan", "network: [", http.StatusBadRequest, nil)

	var web01 importJSON
	c.do(http.MethodPost, "/imports?host=web01", netplanSample, http.StatusCreated, &web01)
	if got := previewHostnames(web01); !slices.Equal(got, []string{"web01"}) {
		t.Errorf("preview server hostnames = %v; want [web01]", got)
	}
	c.do(http.MethodPost, "/imports/"+web01.ID+"/confirm", "", http.StatusNoContent, nil)

	var web02 importJSON
	c.send(urlencodedRequest("/imports", url.Values{"text": {netplanSample}, "host": {"web02"}}), http.StatusCreated, &web02)
	if got := previewHostnames(web02); !slices.Equal(got, []string{"web02"}) {
		t.Errorf("second preview server hostnames = %v; want [web02]", got)
	}
	c.do(http.MethodPost, "/imports/"+web02.ID+"/confirm", "", http.StatusNoContent, nil)

	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	var hosts []string
	for _, n := range g.Nodes {
		if n.Type != "server" {
			continue
		}
		for _, a := range n.Attrs {
			if a.Name == "hostname" {
				hosts = append(hosts, a.Value)
			}
		}
	}
	slices.Sort(hosts)
	if !slices.Equal(hosts, []string{"web01", "web02"}) {
		t.Errorf("graph servers = %v; want web01 and web02 as two nodes", hosts)
	}
}

func TestImportHostNotTaken(t *testing.T) {
	imps := importer.NewRegistry()
	if err := imps.Register(fake{name: "self-named", conf: 1}); err != nil {
		t.Fatal(err)
	}
	c := client{t: t, s: New(openTypes(t), imps), doc: openAPIDoc(t)}
	var e errorJSON
	c.do(http.MethodPost, "/imports?host=web01", "anything", http.StatusUnprocessableEntity, &e)
	if e.Code != codeHostNotTaken {
		t.Errorf("code = %q; want %s", e.Code, codeHostNotTaken)
	}
}

func previewHostnames(imp importJSON) []string {
	var out []string
	for _, n := range imp.Preview.Nodes {
		if n.Type != "server" {
			continue
		}
		for _, v := range n.Values {
			if v.Name == "hostname" && v.New != nil {
				out = append(out, v.New.Value)
			}
		}
	}
	return out
}
