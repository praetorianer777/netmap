package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/discovery"
	"github.com/praetorianer777/netmap/internal/discovery/snmplldp/snmptest"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
)

const (
	discA      = "127.0.0.31"
	discB      = "127.0.0.32"
	discSilent = "127.0.0.33"
)

// discoveryLab starts a router a.lab linked to a switch b.lab, both
// answering SNMP, and an agent at discSilent that never answers.
func discoveryLab(t *testing.T) uint16 {
	t.Helper()
	port, agents := snmptest.Start(t, []string{discA, discB, discSilent})

	var a snmptest.MIB
	a.Local("a.lab", "02:00:00:00:00:0a", snmptest.CapRouter)
	a.Port(1, "ge-0/0/1", "uplink to b")
	a.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:00:0b"), PortSubtype: 5, Port: []byte("Ethernet1"), SysName: "b.lab", Caps: snmptest.CapBridge, Mgmt: discB})
	agents[0].Set(a.Vars)

	var b snmptest.MIB
	b.Local("b.lab", "02:00:00:00:00:0b", snmptest.CapBridge)
	b.Port(1, "Ethernet1", "")
	b.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:00:0a"), PortSubtype: 5, Port: []byte("ge-0/0/1"), SysName: "a.lab", Caps: snmptest.CapRouter, Mgmt: discA})
	agents[1].Set(b.Vars)

	agents[2].Silence()
	return port
}

func discoveryBody(port uint16, community string, seeds ...string) string {
	return fmt.Sprintf(`{"seeds": ["%s"], "hopLimit": 1, "snmp": {"version": "2c", "port": %d, "community": %q}}`,
		strings.Join(seeds, `", "`), port, community)
}

// getDiscovery reads the run id through c, which checks the response
// against the OpenAPI document, and fails when the body carries secret.
func getDiscovery(c client, id, secret string) discoveryJSON {
	c.t.Helper()
	rec := httptest.NewRecorder()
	c.s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, Prefix+"/discoveries/"+id, nil))
	if strings.Contains(rec.Body.String(), secret) {
		c.t.Fatalf("GET /discoveries/%s returns the community: %s", id, rec.Body)
	}
	var out discoveryJSON
	c.do(http.MethodGet, "/discoveries/"+id, "", http.StatusOK, &out)
	return out
}

func waitForDiscovery(c client, id, secret string) (discoveryJSON, []discoveryJSON) {
	c.t.Helper()
	var seen []discoveryJSON
	deadline := time.Now().Add(15 * time.Second)
	for {
		d := getDiscovery(c, id, secret)
		seen = append(seen, d)
		if d.State != discoveryRunning {
			return d, seen
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("discovery %s still running: %+v", id, d)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestStartDiscoveryRun(t *testing.T) {
	req.Verifies(t, "NETMAP-R109")

	port := discoveryLab(t)
	s := newTestServer(t)
	s.discoveries.timeout = 300 * time.Millisecond
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	const community = snmptest.Community

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, Prefix+"/discoveries", strings.NewReader(discoveryBody(port, community, discA, discSilent))))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /discoveries = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), community) {
		t.Errorf("POST /discoveries returns the community: %s", rec.Body)
	}
	var started discoveryJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	if loc := rec.Header().Get("Location"); loc != Prefix+"/discoveries/"+started.ID {
		t.Errorf("Location = %q, want the run's URL", loc)
	}
	if started.State != discoveryRunning || started.DevicesTotal != 2 || started.SNMPVersion != "2c" || started.HopLimit != 1 {
		t.Errorf("started run = %+v, want running with two seeds to visit", started)
	}

	done, seen := waitForDiscovery(c, started.ID, community)
	for i := 1; i < len(seen); i++ {
		if seen[i].DevicesVisited < seen[i-1].DevicesVisited || seen[i].DevicesVisited > seen[i].DevicesTotal {
			t.Errorf("progress went from %d/%d to %d/%d", seen[i-1].DevicesVisited, seen[i-1].DevicesTotal, seen[i].DevicesVisited, seen[i].DevicesTotal)
		}
	}
	if done.State != discoveryDone || done.FinishedAt == nil {
		t.Fatalf("run = %+v, want done", done)
	}
	if done.DevicesVisited != 3 || done.DevicesTotal != 3 {
		t.Errorf("devices visited/total = %d/%d, want 3/3 (two seeds and b.lab)", done.DevicesVisited, done.DevicesTotal)
	}
	if len(done.Errors) != 1 || done.Errors[0].Address != discSilent || !strings.Contains(strings.ToLower(done.Errors[0].Error), "timeout") {
		t.Errorf("errors = %+v, want one timeout for %s", done.Errors, discSilent)
	}
	if done.Import == "" {
		t.Fatal("done run names no pending import")
	}

	var imp importJSON
	c.do(http.MethodGet, "/imports/"+done.Import, "", http.StatusOK, &imp)
	if want := snmplldpSource + ":" + discA + "," + discSilent; imp.Importer != discoveryImporter || imp.Source != want {
		t.Errorf("import importer %q, source %q; want %q from %q", imp.Importer, imp.Source, discoveryImporter, want)
	}
	added := map[graph.ID]string{}
	for _, n := range imp.Preview.Nodes {
		added[n.ID] = n.Type
	}
	if added["router:a.lab"] != "router" || added["switch:b.lab"] != "switch" || len(imp.Preview.Links) != 1 {
		t.Errorf("preview nodes %v, %d links; want router a.lab, switch b.lab and the link between them", added, len(imp.Preview.Links))
	}

	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes) != 0 {
		t.Errorf("graph has %d nodes before the import is confirmed", len(g.Nodes))
	}
	c.do(http.MethodPost, "/imports/"+done.Import+"/confirm", "", http.StatusNoContent, nil)
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes) == 0 || len(g.Links) != 1 {
		t.Errorf("graph after confirm: %d nodes, %d links", len(g.Nodes), len(g.Links))
	}
}

const snmplldpSource = "discovery:snmp-lldp"

func TestDiscoveryStagesNothingWhenInterrupted(t *testing.T) {
	req.Verifies(t, "NETMAP-R98")

	port := discoveryLab(t)

	t.Run("cancelled", func(t *testing.T) {
		s := newTestServer(t)
		s.discoveries.timeout = time.Second
		c := client{t: t, s: s, doc: openAPIDoc(t)}
		var run discoveryJSON
		c.do(http.MethodPost, "/discoveries", discoveryBody(port, snmptest.Community, discSilent), http.StatusAccepted, &run)
		c.do(http.MethodPost, "/discoveries", discoveryBody(port, snmptest.Community, discA), http.StatusConflict, nil)

		var cancelled discoveryJSON
		c.do(http.MethodDelete, "/discoveries/"+run.ID, "", http.StatusOK, &cancelled)
		if cancelled.State != discoveryCancelled || cancelled.Reason != discovery.Cancelled || cancelled.Error == "" {
			t.Errorf("DELETE answered %+v, want cancelled with its reason", cancelled)
		}
		c.do(http.MethodDelete, "/discoveries/"+run.ID, "", http.StatusConflict, nil)
		s.discoveries.wg.Wait()
		got := getDiscovery(c, run.ID, snmptest.Community)
		if got.State != discoveryCancelled || got.Reason != discovery.Cancelled || got.Import != "" || got.FinishedAt == nil {
			t.Errorf("run after cancel = %+v, want cancelled, finished, without import", got)
		}
		c.do(http.MethodPost, "/discoveries", discoveryBody(port, snmptest.Community, discA), http.StatusAccepted, nil)
		s.discoveries.wg.Wait()
	})

	t.Run("nothing found", func(t *testing.T) {
		s := newTestServer(t)
		s.discoveries.timeout = 200 * time.Millisecond
		c := client{t: t, s: s, doc: openAPIDoc(t)}
		var run discoveryJSON
		c.do(http.MethodPost, "/discoveries", discoveryBody(port, "wrong-community", discA), http.StatusAccepted, &run)
		got, _ := waitForDiscovery(c, run.ID, "wrong-community")
		if got.State != discoveryFailed || got.Reason != discovery.NothingFound || got.Import != "" || got.Error == "" || len(got.Errors) != 1 {
			t.Errorf("run = %+v, want failed as nothing-found with one device error and no import", got)
		}
	})

	t.Run("cancelled while staging", func(t *testing.T) {
		s := newTestServer(t)
		staged, err := s.stage(importer.Fragment{Nodes: []importer.NodeEntry{{
			Node:  graph.Node{ID: "r1", Type: "router", Layer: graph.Physical},
			Attrs: []graph.AttrValue{{Name: "hostname", State: graph.Observed, Value: "r1", Source: snmplldpSource}},
		}}}, snmplldpSource)
		if err != nil {
			t.Fatal(err)
		}
		run := &discoveryRun{id: "x", state: discoveryCancelled}
		s.finishDiscovery(run, staged, nil, nil)
		if _, err := s.pending.Get(staged.ID); !errors.Is(err, merge.ErrUnknownImport) {
			t.Errorf("pending import after a cancelled run: %v, want it discarded", err)
		}
		if run.state != discoveryCancelled || run.reason != discovery.Cancelled || run.importID != "" {
			t.Errorf("run = %+v, want cancelled without import", run)
		}
	})
}

func TestStartDiscoveryErrors(t *testing.T) {
	s := newTestServer(t)
	c := client{t: t, s: s, doc: openAPIDoc(t)}
	for name, body := range map[string]string{
		"no seed":               `{"seeds": [" "], "snmp": {"version": "2c", "community": "secret-x"}}`,
		"unknown version":       `{"seeds": ["192.0.2.1"], "snmp": {"version": "1", "community": "secret-x"}}`,
		"v2c without community": `{"seeds": ["192.0.2.1"], "snmp": {"version": "2c"}}`,
		"v3 without user":       `{"seeds": ["192.0.2.1"], "snmp": {"version": "3"}}`,
		"hop limit too high":    `{"seeds": ["192.0.2.1"], "hopLimit": 9, "snmp": {"version": "2c", "community": "secret-x"}}`,
		"unknown field":         `{"seeds": ["192.0.2.1"], "snmp": {"version": "2c", "community": "secret-x", "colour": 1}}`,
	} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, Prefix+"/discoveries", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "secret-x") {
			t.Errorf("%s: %d %s, want 400 without the community", name, rec.Code, rec.Body)
		}
	}
	c.do(http.MethodGet, "/discoveries/nope", "", http.StatusNotFound, nil)
	c.do(http.MethodDelete, "/discoveries/nope", "", http.StatusNotFound, nil)
}
