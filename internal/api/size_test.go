package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/auth"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestOversizedRequestIsRefused(t *testing.T) {
	req.Verifies(t, "NETMAP-R91")

	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	netplan := readFile(t, "../importer/netplan/testdata/web01.yaml")
	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", netplan, http.StatusCreated, &imp)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	c.do(http.MethodPost, "/locations", `{"name":"Europe","level":"region"}`, http.StatusCreated, nil)
	c.do(http.MethodPost, "/imports?format=iproute2&source=iproute2:web01&host=web01", readFile(t, "../importer/iproute2/testdata/web01-link.json"), http.StatusCreated, &imp)
	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	node := url.PathEscape(string(g.Nodes[0].ID))

	state := func() []string {
		var out []string
		for _, path := range []string{"/graph", "/locations", "/positions", "/imports/" + imp.ID} {
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, Prefix+path, nil))
			out = append(out, path+" "+rec.Body.String())
		}
		return out
	}
	before := state()

	// Each body is valid for its route up to the padding, so only its size
	// can be the reason to refuse it.
	pad := func(valid, filler string) string {
		return valid + strings.Repeat(filler, MaxBodyBytes+1-len(valid))
	}
	bodies := map[string]string{
		"POST /imports":            pad(netplan+"\n#", "x"),
		"POST /locations":          pad(`{"name":"Asia","level":"region"}`, " "),
		"PUT /nodes/{id}/location": pad(`{"location":"europe"}`, " "),
		"PUT /positions":           pad(`{"positions":{"a":{"x":1,"y":2}}}`, " "),
		"POST /discoveries":        pad(discoveryBody(161, "public", "192.0.2.1"), " "),
	}
	for _, rt := range routes {
		path := strings.Replace(rt.path, "{id}", node, 1)
		if strings.HasPrefix(rt.path, "/imports/") {
			path = strings.Replace(rt.path, "{id}", imp.ID, 1)
		}
		for _, wildcard := range []string{"{lower}", "{state}", "{name}"} {
			path = strings.ReplaceAll(path, wildcard, "x")
		}
		if rt.path == "/imports" {
			path += "?format=netplan&source=netplan:web02&host=web02"
		}
		body, ok := bodies[rt.method+" "+rt.path]
		if !ok {
			body = pad("", " ")
		}
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			sub := client{t: t, s: s, doc: c.doc}
			sub.send(httptest.NewRequest(rt.method, Prefix+path, strings.NewReader(body)), http.StatusRequestEntityTooLarge, nil)
			unknownLength := httptest.NewRequest(rt.method, Prefix+path, struct{ io.Reader }{strings.NewReader(body)})
			if unknownLength.ContentLength != -1 {
				t.Fatalf("request ContentLength = %d, want -1", unknownLength.ContentLength)
			}
			sub.send(unknownLength, http.StatusRequestEntityTooLarge, nil)
		})
	}
	if after := state(); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("oversized requests changed the server:\nbefore %q\nafter  %q", before, after)
	}

	c.do(http.MethodPost, "/locations", pad(`{"name":"Asia","level":"region"}`, " ")[:MaxBodyBytes], http.StatusCreated, nil)

	dir := t.TempDir()
	if err := auth.AddUser(dir, "alice", []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	s.RequireSignIn(auth.New(dir))
	c.do(http.MethodPost, "/imports?format=netplan", bodies["POST /imports"], http.StatusUnauthorized, nil)
}
