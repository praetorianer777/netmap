package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/auth"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const removalTypes = `types:
  - name: lab-box
    kind: node
    layer: physical
    attributes: [{name: serial}, {name: note}]
    identity: [serial]
  - name: lab-cable
    kind: link
    layer: physical
    attributes: [{name: length}]
    identity: [length]
  - name: lab-tunnel
    kind: link
    layer: overlay
    attributes: [{name: vni}]
    identity: [vni]
`

func newRemovalServer(t *testing.T) (*Server, *int) {
	t.Helper()
	dir := t.TempDir()
	writeTypes(t, dir, removalTypes)
	live, err := types.OpenDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(live)
	val := func(name string, state graph.State, v string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: state, Value: v, Source: "test"}
	}
	for _, err := range []error{
		g.AddNode(graph.Node{ID: "box1", Type: "lab-box", Layer: graph.Physical}, val("serial", graph.Observed, "1"), val("note", graph.Intended, "spare")),
		g.AddNode(graph.Node{ID: "box2", Type: "lab-box", Layer: graph.Physical}, val("serial", graph.Observed, "2")),
		g.AddLink(graph.Link{ID: "cable1", Type: "lab-cable", Layer: graph.Physical, A: "box1", B: "box2"}, val("length", graph.Observed, "3")),
		g.AddLink(graph.Link{ID: "tunnel", Type: "lab-tunnel", Layer: graph.Overlay, A: "box1", B: "box2"}, val("vni", graph.Intended, "42")),
		g.AddRidesOver("tunnel", "cable1", "test"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	saves := new(int)
	return NewForGraph(g, live, importer.Default(), func() error { *saves++; return nil }), saves
}

func TestUserRemovesElementThroughAPI(t *testing.T) {
	req.Verifies(t, "NETMAP-R106")

	s, saves := newRemovalServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	var refused inUseJSON
	c.do(http.MethodDelete, "/nodes/box1", "", http.StatusConflict, &refused)
	want := dependentsJSON{Links: []graph.ID{"cable1", "tunnel"}, RidesOver: []ridesOverJSON{}}
	if refused.Code != codeInUse || !jsonEqual(t, refused.Dependents, want) || !strings.Contains(refused.Error, `"cable1", "tunnel"`) {
		t.Errorf("DELETE nodes/box1 = %+v, want it refused naming %+v", refused, want)
	}
	c.do(http.MethodDelete, "/links/cable1", "", http.StatusConflict, &refused)
	want = dependentsJSON{Links: []graph.ID{}, RidesOver: []ridesOverJSON{{"tunnel", "cable1"}}}
	if !jsonEqual(t, refused.Dependents, want) || !strings.Contains(refused.Error, `"tunnel" ride over it`) {
		t.Errorf("DELETE links/cable1 = %+v, want it refused naming %+v", refused, want)
	}
	c.do(http.MethodDelete, "/links/tunnel", "", http.StatusConflict, &refused)
	if !jsonEqual(t, refused.Dependents, want) {
		t.Errorf("DELETE links/tunnel = %+v, want it refused naming %+v", refused, want)
	}
	if *saves != 0 {
		t.Errorf("refused removals saved the graph %d times", *saves)
	}

	c.do(http.MethodDelete, "/nodes/cable1", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/links/box1", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/nodes/nope", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/nodes/box1/attrs/observed/serial", "", http.StatusUnprocessableEntity, nil)
	c.do(http.MethodDelete, "/nodes/box1/attrs/observed/note", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/nodes/box1/attrs/wished/note", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/links/cable1/attrs/intended/note", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/links/tunnel/rides-over/box1", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/nodes/tunnel/rides-over/cable1", "", http.StatusNotFound, nil)

	var n nodeJSON
	c.do(http.MethodDelete, "/nodes/box1/attrs/intended/note", "", http.StatusOK, &n)
	if n.ID != "box1" || len(n.Attrs) != 1 || n.Attrs[0].Name != "serial" {
		t.Errorf("DELETE nodes/box1/attrs/intended/note = %+v, want box1 with only its serial", n)
	}
	var l linkJSON
	c.do(http.MethodDelete, "/links/tunnel/rides-over/cable1", "", http.StatusOK, &l)
	if l.ID != "tunnel" || len(l.RidesOver) != 0 || l.A != "box1" {
		t.Errorf("DELETE links/tunnel/rides-over/cable1 = %+v, want tunnel riding over nothing", l)
	}
	c.do(http.MethodDelete, "/links/tunnel/rides-over/cable1", "", http.StatusNotFound, nil)

	c.do(http.MethodDelete, "/links/tunnel", "", http.StatusNoContent, nil)
	c.do(http.MethodDelete, "/links/cable1", "", http.StatusNoContent, nil)
	c.do(http.MethodDelete, "/nodes/box1", "", http.StatusNoContent, nil)
	c.do(http.MethodGet, "/nodes/box1", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/nodes/box1", "", http.StatusNotFound, nil)
	if *saves != 5 {
		t.Errorf("saved the graph %d times, want once for each of the 5 removals", *saves)
	}

	var ch changesJSON
	c.do(http.MethodGet, "/changes?from=2000-01-01T00:00:00Z&to=2999-01-01T00:00:00Z", "", http.StatusOK, &ch)
	var removals []string
	for _, x := range ch.Changes {
		if x.Kind == graph.Removed {
			removals = append(removals, string(x.Subject)+" "+string(x.ID)+" "+string(x.Lower)+x.Name+" by "+x.Source)
		}
	}
	wantRemovals := []string{
		"value box1 note by " + LocalUser,
		"rides-over tunnel cable1 by " + LocalUser,
		"link tunnel  by " + LocalUser,
		"value tunnel vni by " + LocalUser,
		"link cable1  by " + LocalUser,
		"value cable1 length by " + LocalUser,
		"node box1  by " + LocalUser,
		"value box1 serial by " + LocalUser,
	}
	if !jsonEqual(t, removals, wantRemovals) {
		t.Errorf("removals in the changes =\n%q\nwant\n%q", removals, wantRemovals)
	}

	t.Run("a signed-in user is recorded as who removed it", func(t *testing.T) {
		s, _ := newRemovalServer(t)
		dir := t.TempDir()
		if err := auth.AddUser(dir, "alice", []byte(testPassword)); err != nil {
			t.Fatal(err)
		}
		s.RequireSignIn(auth.New(dir))
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, Prefix+"/session", strings.NewReader(`{"name":"alice","password":"`+testPassword+`"}`)))
		var cookie *http.Cookie
		for _, ck := range rec.Result().Cookies() {
			if ck.Name == SessionCookie {
				cookie = ck
			}
		}
		if cookie == nil {
			t.Fatalf("sign in = %d %s, no session cookie", rec.Code, rec.Body)
		}
		c := client{t: t, s: s, doc: openAPIDoc(t)}
		r := httptest.NewRequest(http.MethodDelete, Prefix+"/links/tunnel/rides-over/cable1", nil)
		r.AddCookie(cookie)
		c.send(r, http.StatusOK, nil)

		s.mu.RLock()
		got := s.g.Changes(time.Time{}, time.Now().Add(time.Hour))
		s.mu.RUnlock()
		last := got[len(got)-1]
		if last.Kind != graph.Removed || last.Subject != graph.SubjectRidesOver || last.Source != "user:alice" {
			t.Errorf("last change = %+v, want the removed relation by user:alice", last)
		}
	})
}
