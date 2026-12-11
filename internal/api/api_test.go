package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	_ "github.com/praetorianer777/netmap/internal/importer/bpftool"
	_ "github.com/praetorianer777/netmap/internal/importer/ifupdown"
	_ "github.com/praetorianer777/netmap/internal/importer/iproute2"
	_ "github.com/praetorianer777/netmap/internal/importer/lldpd"
	_ "github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestOpenAPICoversRoutes(t *testing.T) {
	req.Verifies(t, "NETMAP-R38")

	doc := openAPIDoc(t)
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("openapi = %q, want 3.1.0", doc.OpenAPI)
	}
	if len(doc.Servers) != 1 || doc.Servers[0].URL != Prefix {
		t.Errorf("servers = %+v, want one server at %s", doc.Servers, Prefix)
	}

	documented := map[string]bool{}
	for path, item := range doc.Paths {
		for method := range item {
			switch method {
			case "get", "put", "post", "delete", "options", "head", "patch", "trace":
				documented[strings.ToUpper(method)+" "+path] = true
			}
		}
	}
	routed := map[string]bool{}
	for _, rt := range routes {
		routed[rt.method+" "+rt.path] = true
	}
	for _, r := range slices.Sorted(maps.Keys(routed)) {
		if !documented[r] {
			t.Errorf("route %s is not in the OpenAPI document", r)
		}
	}
	for _, d := range slices.Sorted(maps.Keys(documented)) {
		if !routed[d] {
			t.Errorf("OpenAPI document describes %s, which is not routed", d)
		}
	}

	var raw any
	if err := json.Unmarshal(openAPI, &raw); err != nil {
		t.Fatal(err)
	}
	checkRefs(t, raw, raw, "#")

	s := newTestServer(t)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, Prefix+"/openapi.json", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), openAPI) {
		t.Errorf("GET openapi.json = %d, body differs from the embedded document: %v", rec.Code, !bytes.Equal(rec.Body.Bytes(), openAPI))
	}
}

func TestImportPreviewConfirm(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes)+len(g.Links) != 0 {
		t.Fatalf("graph starts with %d nodes, %d links, want none", len(g.Nodes), len(g.Links))
	}

	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", readFile(t, "../importer/netplan/testdata/web01.yaml"), http.StatusCreated, &imp)
	if imp.Importer != "netplan" || imp.Source != "netplan:web01" || imp.ID == "" {
		t.Errorf("POST imports = id %q importer %q source %q, want detected netplan with the given source", imp.ID, imp.Importer, imp.Source)
	}
	if len(imp.Preview.Nodes) == 0 {
		t.Fatal("preview lists no nodes")
	}
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes) != 0 {
		t.Errorf("graph holds %d nodes before confirming, want none", len(g.Nodes))
	}
	var again importJSON
	c.do(http.MethodGet, "/imports/"+imp.ID, "", http.StatusOK, &again)
	if !jsonEqual(t, again, imp) {
		t.Errorf("GET imports/{id} = %+v, want %+v", again, imp)
	}

	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes) != len(imp.Preview.Nodes) || len(g.Links) != len(imp.Preview.Links) {
		t.Errorf("graph holds %d nodes, %d links; preview showed %d, %d", len(g.Nodes), len(g.Links), len(imp.Preview.Nodes), len(imp.Preview.Links))
	}
	var n nodeJSON
	c.do(http.MethodGet, "/nodes/"+url.PathEscape(string(imp.Preview.Nodes[0].ID)), "", http.StatusOK, &n)
	if n.ID != imp.Preview.Nodes[0].ID || len(n.Attrs) == 0 {
		t.Errorf("GET nodes/%s = %+v, want the node with its values", imp.Preview.Nodes[0].ID, n)
	}
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNotFound, nil)
	c.do(http.MethodGet, "/imports/"+imp.ID, "", http.StatusNotFound, nil)

	var ip importJSON
	c.do(http.MethodPost, "/imports?format=iproute2&source=iproute2:web01&host=web01", readFile(t, "../importer/iproute2/testdata/web01-link.json"), http.StatusCreated, &ip)
	if ip.Importer != "iproute2" {
		t.Errorf("importer = %q, want iproute2", ip.Importer)
	}
	c.do(http.MethodPost, "/imports/"+ip.ID+"/confirm", "", http.StatusNoContent, nil)
	var after graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &after)
	if len(after.Nodes) <= len(g.Nodes) {
		t.Errorf("graph holds %d nodes after the iproute2 import, want more than %d", len(after.Nodes), len(g.Nodes))
	}

	var lldp importJSON
	c.do(http.MethodPost, "/imports?source=lldpd:web01&host=web01", readFile(t, "../importer/lldpd/testdata/single.json"), http.StatusCreated, &lldp)
	c.do(http.MethodPost, "/imports/"+lldp.ID+"/confirm", "", http.StatusNoContent, nil)
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &after)
	if len(after.Links) == 0 {
		t.Fatal("graph holds no links after the lldpd import")
	}
	var l linkJSON
	c.do(http.MethodGet, "/links/"+url.PathEscape(string(after.Links[0].ID)), "", http.StatusOK, &l)
	if l.ID != after.Links[0].ID || l.A == "" || l.B == "" {
		t.Errorf("GET links/%s = %+v, want the link with its ends", after.Links[0].ID, l)
	}
	c.do(http.MethodGet, "/nodes/no-such-node", "", http.StatusNotFound, nil)
	c.do(http.MethodGet, "/links/no-such-link", "", http.StatusNotFound, nil)
}

func TestDiscardImport(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", readFile(t, "../importer/netplan/testdata/web01.yaml"), http.StatusCreated, &imp)
	c.do(http.MethodDelete, "/imports/"+imp.ID, "", http.StatusNoContent, nil)
	c.do(http.MethodGet, "/imports/"+imp.ID, "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/imports/"+imp.ID, "", http.StatusNotFound, nil)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNotFound, nil)
	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes) != 0 {
		t.Errorf("graph holds %d nodes after discarding, want none", len(g.Nodes))
	}
}

func TestConfirmOutdatedPreview(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	input := readFile(t, "../importer/netplan/testdata/web01.yaml")
	var first, second importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", input, http.StatusCreated, &first)
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", input, http.StatusCreated, &second)
	c.do(http.MethodPost, "/imports/"+first.ID+"/confirm", "", http.StatusNoContent, nil)
	var refused errorJSON
	c.do(http.MethodPost, "/imports/"+second.ID+"/confirm", "", http.StatusConflict, &refused)
	if refused.Code != codePreviewOutdated {
		t.Errorf("code = %q, want %q", refused.Code, codePreviewOutdated)
	}
	c.do(http.MethodGet, "/imports/"+second.ID, "", http.StatusNotFound, nil)
}

func TestImportErrors(t *testing.T) {
	live := openTypes(t)
	imps := importer.NewRegistry()
	for _, imp := range []importer.Importer{
		fake{name: "a", conf: 0.5},
		fake{name: "b", conf: 0.5},
		fake{name: "bad-type", frag: importer.Fragment{Nodes: []importer.NodeEntry{{Node: graph.Node{ID: "x", Type: "no-such-type", Layer: graph.Physical}}}}},
	} {
		if err := imps.Register(imp); err != nil {
			t.Fatal(err)
		}
	}
	c := client{t: t, s: New(live, imps), doc: openAPIDoc(t)}

	var amb ambiguousJSON
	c.do(http.MethodPost, "/imports", "anything", http.StatusConflict, &amb)
	if !slices.Equal(amb.Candidates, []string{"a", "b"}) || amb.Code != codeImporterNeeded {
		t.Errorf("candidates = %v, code %q; want [a b], %q", amb.Candidates, amb.Code, codeImporterNeeded)
	}
	var chosen importJSON
	c.do(http.MethodPost, "/imports?format=b", "anything", http.StatusCreated, &chosen)
	if chosen.Importer != "b" {
		t.Errorf("importer after choosing b = %q", chosen.Importer)
	}
	c.do(http.MethodPost, "/imports?format=nope", "anything", http.StatusBadRequest, nil)
	c.do(http.MethodPost, "/imports?format=bad-type", "anything", http.StatusUnprocessableEntity, nil)

	c = client{t: t, s: newTestServer(t), doc: c.doc}
	c.do(http.MethodPost, "/imports", "this is no known format", http.StatusBadRequest, nil)
	c.do(http.MethodPost, "/imports?format=netplan", "network: [", http.StatusBadRequest, nil)
	c.do(http.MethodPost, "/imports?format=netplan", strings.Repeat("x", MaxBodyBytes+1), http.StatusRequestEntityTooLarge, nil)
}

func TestReadEndpoints(t *testing.T) {
	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	var ts typesJSON
	c.do(http.MethodGet, "/types", "", http.StatusOK, &ts)
	if len(ts.NodeTypes) == 0 || len(ts.LinkTypes) == 0 || len(ts.Layers) != len(graph.Layers()) {
		t.Errorf("GET types = %d node types, %d link types, %d layers; want the built-in types and all layers", len(ts.NodeTypes), len(ts.LinkTypes), len(ts.Layers))
	}
	var imps importersJSON
	c.do(http.MethodGet, "/importers", "", http.StatusOK, &imps)
	var names []string
	for _, i := range imps.Importers {
		names = append(names, i.Name)
	}
	for _, want := range []string{"bpftool", "iproute2", "lldpd", "netplan"} {
		if !slices.Contains(names, want) {
			t.Errorf("GET importers = %v, want %s among them", names, want)
		}
	}
}

func TestUnroutedRequests(t *testing.T) {
	s := newTestServer(t)
	for _, tc := range []struct {
		method, path string
		status       int
		allow        []string
	}{
		{http.MethodGet, Prefix + "/nothing", http.StatusNotFound, nil},
		{http.MethodPost, Prefix + "/graph", http.StatusMethodNotAllowed, []string{"GET"}},
		{http.MethodPut, Prefix + "/imports/X", http.StatusMethodNotAllowed, []string{"GET", "DELETE"}},
	} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		var e errorJSON
		if rec.Code != tc.status || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Error == "" {
			t.Errorf("%s %s = %d %q, want %d with a JSON error", tc.method, tc.path, rec.Code, rec.Body.String(), tc.status)
		}
		if got := rec.Header().Values("Allow"); !slices.Equal(got, tc.allow) {
			t.Errorf("%s %s Allow = %v, want %v", tc.method, tc.path, got, tc.allow)
		}
	}
}

func TestConcurrentUse(t *testing.T) {
	s := newTestServer(t)
	input := readFile(t, "../importer/netplan/testdata/web01.yaml")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, fmt.Sprintf("%s/imports?source=netplan:host%d&host=host%d", Prefix, i, i), strings.NewReader(input)))
			var imp importJSON
			if err := json.Unmarshal(rec.Body.Bytes(), &imp); err != nil || rec.Code != http.StatusCreated {
				t.Errorf("POST imports = %d %s", rec.Code, rec.Body)
				return
			}
			s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, Prefix+"/imports/"+imp.ID+"/confirm", nil))
		})
		wg.Go(func() {
			s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, Prefix+"/graph", nil))
		})
	}
	wg.Wait()
}

type fake struct {
	name string
	conf importer.Confidence
	frag importer.Fragment
}

func (f fake) Name() string                      { return f.name }
func (f fake) Detect([]byte) importer.Confidence { return f.conf }
func (f fake) Import([]byte, string) (importer.Fragment, error) {
	return f.frag, nil
}

func openTypes(t *testing.T) *types.Live {
	t.Helper()
	live, err := types.OpenDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return live
}

func newTestServer(t *testing.T) *Server {
	return New(openTypes(t), importer.Default())
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	jb, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(ja, jb)
}

// client sends requests to a Server and checks every response against the
// OpenAPI document: the status must be documented for the route, and a
// JSON body must match the documented schema.
type client struct {
	t   *testing.T
	s   *Server
	doc *document
}

func (c client) do(method, path, body string, wantStatus int, out any) {
	c.t.Helper()
	c.send(httptest.NewRequest(method, Prefix+path, strings.NewReader(body)), wantStatus, out)
}

func (c client) send(r *http.Request, wantStatus int, out any) {
	c.t.Helper()
	method, path := r.Method, r.URL.Path
	rec := httptest.NewRecorder()
	c.s.ServeHTTP(rec, r)
	if rec.Code != wantStatus {
		c.t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body, wantStatus)
	}
	_, pattern := c.s.mux.Handler(r)
	route := strings.TrimPrefix(strings.SplitN(pattern, " ", 2)[1], Prefix)
	resp, ok := c.doc.response(c.doc.Paths[route][strings.ToLower(method)], fmt.Sprint(rec.Code))
	if !ok {
		c.t.Fatalf("%s %s answered %d, which the OpenAPI document does not list", method, route, rec.Code)
	}
	media, hasBody := resp.Content["application/json"]
	if hasBody != (rec.Body.Len() > 0) {
		c.t.Fatalf("%s %s %d: body %q, documented with body: %v", method, route, rec.Code, rec.Body, hasBody)
	}
	if !hasBody {
		return
	}
	var v any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	c.doc.validate(c.t, fmt.Sprintf("%s %s %d", method, route, rec.Code), media.Schema, v)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			c.t.Fatal(err)
		}
	}
}
