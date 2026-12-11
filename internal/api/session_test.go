package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/auth"
	"github.com/praetorianer777/netmap/internal/req"
)

const testPassword = "correct horse battery"

func TestRequestsWithoutSignInAreRefused(t *testing.T) {
	req.Verifies(t, "NETMAP-R111")

	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	input := readFile(t, "../importer/netplan/testdata/web01.yaml")
	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", input, http.StatusCreated, &imp)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	c.do(http.MethodPost, "/locations", `{"name":"Secret Site","level":"region"}`, http.StatusCreated, nil)
	var pending importJSON
	c.do(http.MethodPost, "/imports?format=iproute2&source=iproute2:web01&host=web01", readFile(t, "../importer/iproute2/testdata/web01-link.json"), http.StatusCreated, &pending)
	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	graphBefore := get(t, s, "/graph", nil).Body.String()

	secrets := []string{"Secret Site", "secret-site", "netplan:web01", "iproute2:web01", pending.ID}
	for _, n := range g.Nodes {
		secrets = append(secrets, string(n.ID))
	}
	ids := map[string]string{
		"/nodes/":   url.PathEscape(string(g.Nodes[0].ID)),
		"/imports/": pending.ID,
	}
	if len(g.Links) > 0 {
		ids["/links/"] = url.PathEscape(string(g.Links[0].ID))
	}

	dir := t.TempDir()
	if err := auth.AddUser(dir, "alice", []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	s.RequireSignIn(auth.New(dir))

	request := func(rt route, cookie *http.Cookie) *http.Request {
		path := rt.path
		for prefix, id := range ids {
			if strings.HasPrefix(path, prefix) {
				path = strings.Replace(path, "{id}", id, 1)
			}
		}
		for _, wildcard := range []string{"{id}", "{lower}", "{state}", "{name}"} {
			path = strings.ReplaceAll(path, wildcard, "x")
		}
		r := httptest.NewRequest(rt.method, Prefix+path, strings.NewReader(input))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return r
	}
	refused := func(r *http.Request) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without sign-in = %d, want 401", r.Method, r.URL.Path, rec.Code)
		}
		var e errorJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error == "" {
			t.Errorf("%s %s without sign-in: body %q is no JSON error", r.Method, r.URL.Path, rec.Body)
		}
		for _, secret := range secrets {
			if strings.Contains(rec.Body.String(), secret) {
				t.Errorf("%s %s without sign-in: body %q holds %q from the graph", r.Method, r.URL.Path, rec.Body, secret)
			}
		}
		if len(rec.Result().Cookies()) > 0 {
			t.Errorf("%s %s without sign-in set cookies %v", r.Method, r.URL.Path, rec.Result().Cookies())
		}
	}

	forged := &http.Cookie{Name: SessionCookie, Value: "forged"}
	var covered int
	for _, rt := range routes {
		if publicRoutes[rt.method+" "+Prefix+rt.path] {
			continue
		}
		covered++
		refused(request(rt, nil))
		refused(request(rt, forged))
		c.send(request(rt, nil), http.StatusUnauthorized, nil)
	}
	if covered < len(routes)-len(publicRoutes) {
		t.Fatalf("checked %d routes, want every route but signing in", covered)
	}
	refused(httptest.NewRequest(http.MethodGet, Prefix+"/no-such-route", nil))
	refused(httptest.NewRequest(http.MethodPatch, Prefix+"/graph", nil))

	c.do(http.MethodPost, "/session", `{"name":"alice","password":"wrong password!"}`, http.StatusUnauthorized, nil)
	c.do(http.MethodPost, "/session", `{"name":"bob","password":"`+testPassword+`"}`, http.StatusUnauthorized, nil)
	c.do(http.MethodPost, "/session", `not json`, http.StatusBadRequest, nil)

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, Prefix+"/session", strings.NewReader(`{"name":"alice","password":"`+testPassword+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("sign in = %d %s, want 200", rec.Code, rec.Body)
	}
	var cookie *http.Cookie
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == SessionCookie {
			cookie = ck
		}
	}
	if cookie == nil || cookie.Value == "" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api/" {
		t.Fatalf("sign in set cookie %+v, want an HttpOnly SameSite=Strict session cookie for /api/", cookie)
	}

	for _, rt := range routes {
		if rt.method != http.MethodGet {
			continue
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, request(rt, cookie))
		if rec.Code == http.StatusUnauthorized {
			t.Errorf("GET %s signed in = 401 %s", rt.path, rec.Body)
		}
	}
	if got := get(t, s, "/graph", cookie).Body.String(); got != graphBefore {
		t.Errorf("GET /graph signed in = %s, want %s", got, graphBefore)
	}
	var who sessionJSON
	if err := json.Unmarshal(get(t, s, "/session", cookie).Body.Bytes(), &who); err != nil || who != (sessionJSON{"alice", true}) {
		t.Errorf("GET /session signed in = %+v, want alice with sign-in required", who)
	}
	if rec := get(t, s, "/imports/"+pending.ID, cookie); rec.Code != http.StatusOK {
		t.Errorf("pending import after refused requests = %d, want it still pending", rec.Code)
	}

	cross := httptest.NewRequest(http.MethodPost, Prefix+"/locations", strings.NewReader(`{"name":"Evil","level":"region"}`))
	cross.Header.Set("Sec-Fetch-Site", "same-site")
	cross.AddCookie(cookie)
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, cross)
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST /locations from another origin = %d, want 403", rec.Code)
	}

	out := httptest.NewRequest(http.MethodDelete, Prefix+"/session", nil)
	out.AddCookie(cookie)
	c.send(out, http.StatusNoContent, nil)
	refused(request(route{http.MethodGet, "/graph", nil}, cookie))
}

func TestSessionWithoutSignIn(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	var got sessionJSON
	c.do(http.MethodGet, "/session", "", http.StatusOK, &got)
	if got != (sessionJSON{}) {
		t.Errorf("GET /session on loopback = %+v, want sign-in not required", got)
	}
	c.do(http.MethodPost, "/session", `{"name":"alice","password":"`+testPassword+`"}`, http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/session", "", http.StatusNoContent, nil)
	c.do(http.MethodGet, "/graph", "", http.StatusOK, nil)
}

func TestSignInIsLimited(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	dir := t.TempDir()
	if err := auth.AddUser(dir, "alice", []byte(testPassword)); err != nil {
		t.Fatal(err)
	}
	s.RequireSignIn(auth.New(dir))
	for range auth.MaxFailures {
		c.do(http.MethodPost, "/session", `{"name":"alice","password":"wrong password!"}`, http.StatusUnauthorized, nil)
	}
	r := httptest.NewRequest(http.MethodPost, Prefix+"/session", strings.NewReader(`{"name":"alice","password":"`+testPassword+`"}`))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("sign-in after %d failures = %d, Retry-After %q; want 429 with Retry-After", auth.MaxFailures, rec.Code, rec.Header().Get("Retry-After"))
	}
}

func get(t *testing.T, s *Server, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, Prefix+path, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	return rec
}
