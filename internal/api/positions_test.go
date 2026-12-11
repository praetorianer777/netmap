package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestPositionsSurviveImport(t *testing.T) {
	req.Verifies(t, "NETMAP-R35")
	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}

	var got positionsJSON
	c.do(http.MethodGet, "/positions", "", http.StatusOK, &got)
	if got.Positions == nil || len(got.Positions) != 0 {
		t.Fatalf("GET positions on a new server = %+v, want an empty object", got)
	}

	c.do(http.MethodPut, "/positions", `{"positions":{"a":{"x":10,"y":-20.5},"b":{"x":0,"y":0}}}`, http.StatusNoContent, nil)
	c.do(http.MethodPut, "/positions", `{"positions":{"b":{"x":3,"y":4},"gone":{"x":1,"y":1}}}`, http.StatusNoContent, nil)
	want := map[graph.ID]Position{"a": {10, -20.5}, "b": {3, 4}, "gone": {1, 1}}
	c.do(http.MethodGet, "/positions", "", http.StatusOK, &got)
	if !maps.Equal(got.Positions, want) {
		t.Errorf("GET positions = %v, want %v", got.Positions, want)
	}

	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", readFile(t, "../importer/netplan/testdata/web01.yaml"), http.StatusCreated, &imp)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	c.do(http.MethodGet, "/positions", "", http.StatusOK, &got)
	if !maps.Equal(got.Positions, want) {
		t.Errorf("GET positions after an import = %v, want %v", got.Positions, want)
	}
}

func TestPutPositionsErrors(t *testing.T) {
	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	c.do(http.MethodPut, "/positions", `{"positions":{"keep":{"x":1,"y":2}}}`, http.StatusNoContent, nil)

	for _, body := range []string{
		``,
		`not json`,
		`{}`,
		`{"positions":null}`,
		`{"positions":[]}`,
		`{"positions":{"a":{"x":1}}}`,
		`{"positions":{"a":{"y":1}}}`,
		`{"positions":{"a":{"x":"1","y":2}}}`,
		`{"positions":{"a":{"x":1e999,"y":2}}}`,
		`{"positions":{"":{"x":1,"y":2}}}`,
		`{"positions":{"a":{"x":1,"y":2,"z":3}}}`,
		`{"positions":{"a":{"x":1,"y":2}},"extra":1}`,
		`{"positions":{"keep":{"x":9,"y":9},"bad":{"x":1}}}`,
		`{"positions":{}} {"positions":{}}`,
	} {
		c.do(http.MethodPut, "/positions", body, http.StatusBadRequest, nil)
	}
	c.do(http.MethodPut, "/positions", `{"positions":{"a":{"x":1,"y":2}},"pad":"`+strings.Repeat("x", MaxBodyBytes)+`"}`, http.StatusRequestEntityTooLarge, nil)

	var got positionsJSON
	c.do(http.MethodGet, "/positions", "", http.StatusOK, &got)
	if want := map[graph.ID]Position{"keep": {1, 2}}; !maps.Equal(got.Positions, want) {
		t.Errorf("GET positions after refused requests = %v, want %v", got.Positions, want)
	}
}

func TestPutPositionsSaves(t *testing.T) {
	s := newTestServer(t)
	var saved map[graph.ID]Position
	var fail error
	s.KeepPositions(map[graph.ID]Position{"old": {1, 2}}, func(m map[graph.ID]Position) error {
		if fail != nil {
			return fail
		}
		saved = m
		return nil
	})
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	c.do(http.MethodPut, "/positions", `{"positions":{"a":{"x":3,"y":4}}}`, http.StatusNoContent, nil)
	want := map[graph.ID]Position{"old": {1, 2}, "a": {3, 4}}
	if !maps.Equal(saved, want) {
		t.Errorf("saved positions = %v, want the full set %v", saved, want)
	}

	fail = errors.New("disk full")
	var e errorJSON
	c.do(http.MethodPut, "/positions", `{"positions":{"a":{"x":9,"y":9},"b":{"x":5,"y":6}}}`, http.StatusInternalServerError, &e)
	if !strings.Contains(e.Error, "not saved") || !strings.Contains(e.Error, "disk full") {
		t.Errorf("PUT with a failing save = %q, want it to say the positions were not saved and why", e.Error)
	}
	var got positionsJSON
	c.do(http.MethodGet, "/positions", "", http.StatusOK, &got)
	if !maps.Equal(got.Positions, want) {
		t.Errorf("GET positions after a failed save = %v, want the saved %v", got.Positions, want)
	}
}

func TestPositionsConcurrentUse(t *testing.T) {
	s := newTestServer(t)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			body := fmt.Sprintf(`{"positions":{"n%d":{"x":%d,"y":%d}}}`, i, i, -i)
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, Prefix+"/positions", strings.NewReader(body)))
			if rec.Code != http.StatusNoContent {
				t.Errorf("PUT positions = %d %s", rec.Code, rec.Body)
			}
		})
		wg.Go(func() {
			s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, Prefix+"/positions", nil))
		})
	}
	wg.Wait()

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, Prefix+"/positions", nil))
	var got positionsJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for i := range 16 {
		id := graph.ID(fmt.Sprintf("n%d", i))
		if p, ok := got.Positions[id]; !ok || p != (Position{float64(i), float64(-i)}) {
			t.Errorf("position of %s = %v, %v; want {%d %d}", id, p, ok, i, -i)
		}
	}
}

func TestDeletePositions(t *testing.T) {
	req.Verifies(t, "NETMAP-R103")
	s := newTestServer(t)
	var saved map[graph.ID]Position
	var fail error
	s.KeepPositions(map[graph.ID]Position{"a": {1, 2}, "b": {3, 4}, "c": {5, 6}}, func(m map[graph.ID]Position) error {
		if fail != nil {
			return fail
		}
		saved = m
		return nil
	})
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	get := func() map[graph.ID]Position {
		var got positionsJSON
		c.do(http.MethodGet, "/positions", "", http.StatusOK, &got)
		return got.Positions
	}

	for _, query := range []string{"", "?all=false", "?all=1", "?all=true&node=a", "?node=", "?node=a&node="} {
		c.do(http.MethodDelete, "/positions"+query, "", http.StatusBadRequest, nil)
	}
	if want := (map[graph.ID]Position{"a": {1, 2}, "b": {3, 4}, "c": {5, 6}}); !maps.Equal(get(), want) {
		t.Fatalf("positions after refused deletes = %v, want %v", get(), want)
	}

	c.do(http.MethodDelete, "/positions?node=a&node=c&node=unknown", "", http.StatusNoContent, nil)
	want := map[graph.ID]Position{"b": {3, 4}}
	if !maps.Equal(get(), want) || !maps.Equal(saved, want) {
		t.Errorf("after deleting a and c: positions %v, saved %v; want %v", get(), saved, want)
	}

	fail = errors.New("disk full")
	var e errorJSON
	c.do(http.MethodDelete, "/positions?all=true", "", http.StatusInternalServerError, &e)
	if !strings.Contains(e.Error, "disk full") {
		t.Errorf("DELETE with a failing save = %q, want it to say why", e.Error)
	}
	if !maps.Equal(get(), want) {
		t.Errorf("positions after a failed delete = %v, want the saved %v", get(), want)
	}

	fail = nil
	c.do(http.MethodDelete, "/positions?all=true", "", http.StatusNoContent, nil)
	if got := get(); got == nil || len(got) != 0 || saved == nil || len(saved) != 0 {
		t.Errorf("after deleting all: positions %v, saved %v; want both empty", got, saved)
	}
}
