package api

import (
	"net/http"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
)

func TestDrift(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	var empty driftReportJSON
	c.do(http.MethodGet, "/drift", "", http.StatusOK, &empty)
	if empty.Drift == nil || len(empty.Drift) != 0 {
		t.Errorf("GET drift on an empty graph = %+v, want an empty list", empty)
	}

	for _, n := range []graph.Node{
		{ID: "sw1", Type: "switch", Layer: graph.Physical},
		{ID: "sw2", Type: "switch", Layer: graph.Physical},
	} {
		if err := s.g.AddNode(n, graph.AttrValue{Name: "hostname", State: graph.Observed, Value: string(n.ID), Source: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []struct {
		id                 graph.ID
		name               string
		intended, observed string
	}{
		{"sw1", "model", "QFX5120", "QFX5110"},
		{"sw1", "vendor", "Juniper", "Arista"},
		{"sw2", "model", "QFX5120", "QFX5110"},
		{"sw2", "vendor", "Juniper", "Juniper"},
	} {
		if err := s.g.SetAttr(v.id, graph.Intended, v.name, v.intended, "user:alice"); err != nil {
			t.Fatal(err)
		}
		if err := s.g.SetAttr(v.id, graph.Observed, v.name, v.observed, "collector:snmp"); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", []string{"sw1 model", "sw1 vendor", "sw2 model"}},
		{"?element=sw1", []string{"sw1 model", "sw1 vendor"}},
		{"?element=sw1&element=sw2", []string{"sw1 model", "sw1 vendor", "sw2 model"}},
		{"?attr=model", []string{"sw1 model", "sw2 model"}},
		{"?attr=model&attr=vendor", []string{"sw1 model", "sw1 vendor", "sw2 model"}},
		{"?layer=physical", []string{"sw1 model", "sw1 vendor", "sw2 model"}},
		{"?layer=l2&layer=l3", nil},
		{"?layer=l2&layer=physical&attr=model", []string{"sw1 model", "sw2 model"}},
		{"?element=sw2&layer=physical&attr=model", []string{"sw2 model"}},
		{"?element=nope", nil},
		{"?attr=nope", nil},
	} {
		var got driftReportJSON
		c.do(http.MethodGet, "/drift"+tc.query, "", http.StatusOK, &got)
		var keys []string
		for _, d := range got.Drift {
			if d.Kind == graph.DriftMismatch {
				keys = append(keys, string(d.ID)+" "+d.Name)
			}
		}
		if !slices.Equal(keys, tc.want) {
			t.Errorf("GET drift%s = %v, want %v", tc.query, keys, tc.want)
		}
	}

	var one driftReportJSON
	c.do(http.MethodGet, "/drift?element=sw1&attr=model", "", http.StatusOK, &one)
	if len(one.Drift) != 1 {
		t.Fatalf("GET drift?element=sw1&attr=model = %+v, want one entry", one.Drift)
	}
	d := one.Drift[0]
	if d.Intended.Value != "QFX5120" || d.Intended.Source != "user:alice" || d.Intended.At.IsZero() ||
		d.Observed.Value != "QFX5110" || d.Observed.Source != "collector:snmp" || d.Observed.At.IsZero() {
		t.Errorf("GET drift?element=sw1&attr=model = %+v, want intended QFX5120 from user:alice and observed QFX5110 from collector:snmp, both with a time", d)
	}

	for _, q := range []string{"?layer=l9", "?layer=", "?layer=physical&layer=L2"} {
		c.do(http.MethodGet, "/drift"+q, "", http.StatusBadRequest, nil)
	}
}

func TestDriftShowsMalformedObservedValues(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	for _, id := range []graph.ID{"sw1", "sw2"} {
		if err := s.g.AddNode(graph.Node{ID: id, Type: "switch", Layer: graph.Physical},
			graph.AttrValue{Name: "hostname", State: graph.Observed, Value: string(id), Source: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.g.SetAttr("sw1", graph.Observed, "management-address", "10.0.0.300", "collector:snmp"); err != nil {
		t.Fatal(err)
	}
	if err := s.g.SetAttr("sw2", graph.Intended, "management-address", "10.0.0.2", "user:alice"); err != nil {
		t.Fatal(err)
	}
	if err := s.g.SetAttr("sw2", graph.Observed, "management-address", "10.0.0.2/24", "collector:snmp"); err != nil {
		t.Fatal(err)
	}

	var got driftReportJSON
	c.do(http.MethodGet, "/drift?attr=management-address", "", http.StatusOK, &got)
	if len(got.Drift) != 2 {
		t.Fatalf("GET drift = %+v, want the two malformed addresses", got.Drift)
	}
	if d := got.Drift[0]; d.ID != "sw1" || d.Intended != nil || d.Observed.Value != "10.0.0.300" || d.Observed.Malformed == "" {
		t.Errorf("GET drift [0] = %+v, want sw1 observed 10.0.0.300 marked malformed without an intended value", d)
	}
	if d := got.Drift[1]; d.ID != "sw2" || d.Intended == nil || d.Intended.Value != "10.0.0.2" || d.Intended.Malformed != "" ||
		d.Observed.Value != "10.0.0.2/24" || d.Observed.Malformed == "" {
		t.Errorf("GET drift [1] = %+v, want sw2 intended 10.0.0.2 and observed 10.0.0.2/24 marked malformed", d)
	}

	var n nodeJSON
	c.do(http.MethodGet, "/nodes/sw2", "", http.StatusOK, &n)
	for _, a := range n.Attrs {
		wantMalformed := a.Name == "management-address" && a.State == graph.Observed
		if (a.Malformed != "") != wantMalformed {
			t.Errorf("GET nodes/sw2 attribute %s %s malformed = %q, want malformed: %v", a.Name, a.State, a.Malformed, wantMalformed)
		}
	}
}

func TestDriftShowsIntendedValuesNeverObserved(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	if err := s.g.AddNode(graph.Node{ID: "sw1", Type: "switch", Layer: graph.Physical},
		graph.AttrValue{Name: "hostname", State: graph.Observed, Value: "sw1", Source: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := s.g.SetAttr("sw1", graph.Intended, "model", "QFX5120", "user:alice"); err != nil {
		t.Fatal(err)
	}

	var got driftReportJSON
	c.do(http.MethodGet, "/drift?attr=model", "", http.StatusOK, &got)
	if len(got.Drift) != 1 {
		t.Fatalf("GET drift?attr=model = %+v, want the model never observed", got.Drift)
	}
	if d := got.Drift[0]; d.ID != "sw1" || d.Name != "model" || d.Kind != graph.DriftNeverObserved ||
		d.Intended == nil || d.Intended.Value != "QFX5120" || d.Observed != nil {
		t.Errorf("GET drift?attr=model [0] = %+v, want sw1 model never observed with intended QFX5120 and no observed value", d)
	}
}

func TestDriftShowsObservedValuesNeverIntended(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	if err := s.g.AddNode(graph.Node{ID: "sw1", Type: "switch", Layer: graph.Physical},
		graph.AttrValue{Name: "hostname", State: graph.Observed, Value: "sw1", Source: "collector:snmp"}); err != nil {
		t.Fatal(err)
	}

	var got driftReportJSON
	c.do(http.MethodGet, "/drift", "", http.StatusOK, &got)
	if len(got.Drift) != 1 {
		t.Fatalf("GET drift = %+v, want the hostname never intended", got.Drift)
	}
	if d := got.Drift[0]; d.ID != "sw1" || d.Name != "hostname" || d.Kind != graph.DriftNeverIntended ||
		d.Intended != nil || d.Observed == nil || d.Observed.Value != "sw1" {
		t.Errorf("GET drift [0] = %+v, want sw1 hostname never intended with observed sw1 and no intended value", d)
	}
}

func TestDriftMarksObservationsOlderThanIntent(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	if err := s.g.AddNode(graph.Node{ID: "sw1", Type: "switch", Layer: graph.Physical},
		graph.AttrValue{Name: "hostname", State: graph.Observed, Value: "sw1", Source: "test"}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		id                  graph.ID
		state               graph.State
		name, value, source string
	}{
		{"sw1", graph.Intended, "vendor", "Juniper", "user:alice"},
		{"sw1", graph.Observed, "vendor", "Arista", "collector:snmp"},
		{"sw1", graph.Observed, "model", "QFX5110", "collector:snmp"},
		{"sw1", graph.Intended, "model", "QFX5120", "user:alice"},
	} {
		if err := s.g.SetAttr(v.id, v.state, v.name, v.value, v.source); err != nil {
			t.Fatal(err)
		}
	}

	var got driftReportJSON
	c.do(http.MethodGet, "/drift?attr=model&attr=vendor", "", http.StatusOK, &got)
	if len(got.Drift) != 2 {
		t.Fatalf("GET drift = %+v, want model and vendor", got.Drift)
	}
	if d := got.Drift[0]; d.Name != "model" || !d.NotYetObserved {
		t.Errorf("GET drift [0] = %+v, want model marked not yet observed since its intended value is newer", d)
	}
	if d := got.Drift[1]; d.Name != "vendor" || d.NotYetObserved {
		t.Errorf("GET drift [1] = %+v, want vendor not marked since it was observed after the intent", d)
	}
}
