package api

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
)

func TestChanges(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	query := func(from, to time.Time) string {
		return "/changes?" + url.Values{"from": {from.Format(time.RFC3339Nano)}, "to": {to.Format(time.RFC3339Nano)}}.Encode()
	}

	start := time.Now().Add(-time.Second)
	var empty changesJSON
	c.do(http.MethodGet, query(start, start.Add(time.Hour)), "", http.StatusOK, &empty)
	if empty.Changes == nil || len(empty.Changes) != 0 {
		t.Errorf("GET changes on an empty graph = %+v, want an empty list", empty)
	}

	if err := s.g.AddLocation(graph.Location{ID: "eu", Level: graph.Region}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []graph.ID{"sw1", "sw2"} {
		err := s.g.AddNode(graph.Node{ID: id, Type: "switch", Layer: graph.Physical, Source: "test"},
			graph.AttrValue{Name: "hostname", State: graph.Observed, Value: string(id), Source: "test"})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.g.Place("sw1", "eu", "user:test"); err != nil {
		t.Fatal(err)
	}
	if err := s.g.SetAttr("sw1", graph.Observed, "hostname", "core1", "user:alice"); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Second)

	var got changesJSON
	c.do(http.MethodGet, query(start, end), "", http.StatusOK, &got)
	want := []changeJSON{
		{Kind: graph.Added, Subject: graph.SubjectLocation, Source: graph.UnknownSource, ID: "eu"},
		{Kind: graph.Added, Subject: graph.SubjectNode, Source: "test", ID: "sw1"},
		{Kind: graph.Added, Subject: graph.SubjectValue, Source: "test", ID: "sw1", Name: "hostname", State: graph.Observed, New: "sw1"},
		{Kind: graph.Added, Subject: graph.SubjectNode, Source: "test", ID: "sw2"},
		{Kind: graph.Added, Subject: graph.SubjectValue, Source: "test", ID: "sw2", Name: "hostname", State: graph.Observed, New: "sw2"},
		{Kind: graph.Added, Subject: graph.SubjectPlacement, Source: "user:test", ID: "sw1", New: "eu"},
		{Kind: graph.Changed, Subject: graph.SubjectValue, Source: "user:alice", ID: "sw1", Name: "hostname", State: graph.Observed, Old: "sw1", New: "core1"},
	}
	if len(got.Changes) != len(want) {
		t.Fatalf("GET changes = %+v, want %d changes", got.Changes, len(want))
	}
	for i, ch := range got.Changes {
		if ch.At.Before(start) || ch.At.After(end) {
			t.Errorf("change %d at %s, want between %s and %s", i, ch.At, start, end)
		}
		ch.At = time.Time{}
		if ch != want[i] {
			t.Errorf("change %d = %+v, want %+v", i, ch, want[i])
		}
	}

	c.do(http.MethodGet, query(end, end.Add(time.Hour)), "", http.StatusOK, &empty)
	if len(empty.Changes) != 0 {
		t.Errorf("GET changes after the last change = %+v, want none", empty.Changes)
	}

	for _, q := range []string{
		"/changes",
		"/changes?from=2026-12-01T09:00:00Z",
		"/changes?to=2026-12-01T09:00:00Z",
		"/changes?from=yesterday&to=2026-12-01T09:00:00Z",
		"/changes?from=2026-12-01T10:00:00Z&to=2026-12-01T09:00:00Z",
	} {
		c.do(http.MethodGet, q, "", http.StatusBadRequest, nil)
	}
}
