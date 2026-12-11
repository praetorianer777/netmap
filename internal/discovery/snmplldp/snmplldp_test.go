package snmplldp_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/discovery"
	"github.com/praetorianer777/netmap/internal/discovery/snmplldp"
	"github.com/praetorianer777/netmap/internal/discovery/snmplldp/snmptest"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const (
	addrA = "127.0.0.11"
	addrB = "127.0.0.12"
	addrC = "127.0.0.13"
	addrD = "127.0.0.14"
)

// lab starts the simulated network: a chain a.lab – b.lab – c.lab of
// agents; n.lab, a server without management address, hangs off a.lab;
// e.lab, likewise without one, hangs off c.lab; d.lab hangs off b.lab and
// its agent never answers.
func lab(t *testing.T) (uint16, map[string]*snmptest.Agent) {
	t.Helper()
	port, agents := snmptest.Start(t, []string{addrA, addrB, addrC, addrD})

	var a snmptest.MIB
	a.Local("a.lab", "02:00:00:00:00:0a", snmptest.CapRouter)
	a.Port(1, "ge-0/0/1", "uplink to b")
	a.Port(2, "ge-0/0/2", "server n")
	a.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:00:0b"), PortSubtype: 5, Port: []byte("Ethernet1"), SysName: "b.lab", Caps: snmptest.CapBridge | snmptest.CapRouter, Mgmt: addrB})
	a.Remote(0, 2, 2, snmptest.Remote{ChassisSubtype: 7, Chassis: []byte("n-chassis"), PortSubtype: 3, Port: snmptest.MACBytes("02:00:00:00:01:01"), PortDesc: "eth0", SysName: "n.lab", Caps: snmptest.CapStation})
	agents[0].Set(a.Vars)

	var b snmptest.MIB
	b.Local("b.lab", "02:00:00:00:00:0b", snmptest.CapBridge|snmptest.CapRouter)
	b.Port(1, "Ethernet1", "")
	b.Port(2, "Ethernet2", "")
	b.Port(3, "Ethernet3", "")
	b.Remote(300, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:00:0a"), PortSubtype: 5, Port: []byte("ge-0/0/1"), SysName: "a.lab", Caps: snmptest.CapRouter, Mgmt: addrA})
	b.Remote(300, 2, 2, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:00:0c"), PortSubtype: 5, Port: []byte("xe-1"), SysName: "c.lab", Caps: snmptest.CapRouter, Mgmt: addrC})
	b.Remote(300, 3, 3, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:00:0d"), PortSubtype: 5, Port: []byte("eth1"), SysName: "d.lab", Mgmt: addrD})
	agents[1].Set(b.Vars)

	var c snmptest.MIB
	c.Local("c.lab", "02:00:00:00:00:0c", snmptest.CapRouter)
	c.Port(1, "xe-1", "")
	c.Port(2, "xe-2", "")
	c.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:00:0b"), PortSubtype: 5, Port: []byte("Ethernet2"), SysName: "b.lab", Caps: snmptest.CapBridge | snmptest.CapRouter, Mgmt: addrB})
	c.Remote(0, 2, 4, snmptest.Remote{ChassisSubtype: 7, Chassis: []byte("e-chassis"), PortSubtype: 5, Port: []byte("eth0"), SysName: "e.lab", Caps: snmptest.CapStation})
	agents[2].Set(c.Vars)

	agents[3].Silence()

	return port, map[string]*snmptest.Agent{"a": agents[0], "b": agents[1], "c": agents[2], "d": agents[3]}
}

type device struct {
	typ   string
	attrs map[string]string
}

type summary struct {
	devices    map[string]device
	interfaces map[string]map[string]string
	links      []string
}

func attrs(vs []graph.AttrValue, source string, t *testing.T) map[string]string {
	t.Helper()
	m := map[string]string{}
	for _, v := range vs {
		if v.State != graph.Observed || v.Source != source {
			t.Errorf("attribute %s = %v: state %v, source %q, want observed from %q", v.Name, v.Value, v.State, v.Source, source)
		}
		m[v.Name] = fmt.Sprint(v.Value)
	}
	return m
}

func summarise(t *testing.T, f importer.Fragment, source string) summary {
	t.Helper()
	s := summary{devices: map[string]device{}, interfaces: map[string]map[string]string{}}
	names := map[graph.ID]string{}
	for _, n := range f.Nodes {
		a := attrs(n.Attrs, source, t)
		if n.Node.Layer != graph.Physical {
			t.Errorf("node %s on layer %v, want physical", n.Node.ID, n.Node.Layer)
		}
		if n.Node.Type == "interface" {
			key := a["device"] + "/" + a["name"]
			s.interfaces[key] = a
			names[n.Node.ID] = key
			continue
		}
		s.devices[a["hostname"]] = device{n.Node.Type, a}
	}
	for _, l := range f.Links {
		a := attrs(l.Attrs, source, t)
		end := func(p string) string { return a[p+"-device"] + "/" + a[p+"-interface"] }
		if names[l.Link.A] != end("a") || names[l.Link.B] != end("b") {
			t.Errorf("link %s joins %s and %s, attributes say %s and %s", l.Link.ID, names[l.Link.A], names[l.Link.B], end("a"), end("b"))
		}
		if l.Link.Type != "ethernet-link" {
			t.Errorf("link %s has type %s", l.Link.ID, l.Link.Type)
		}
		s.links = append(s.links, end("a")+" -- "+end("b"))
	}
	slices.Sort(s.links)
	return s
}

func (got summary) check(t *testing.T, want summary) {
	t.Helper()
	for _, h := range slices.Sorted(maps.Keys(want.devices)) {
		w, g := want.devices[h], got.devices[h]
		if g.typ != w.typ || !maps.Equal(g.attrs, w.attrs) {
			t.Errorf("device %s = %s %v, want %s %v", h, g.typ, g.attrs, w.typ, w.attrs)
		}
	}
	for h := range got.devices {
		if _, ok := want.devices[h]; !ok {
			t.Errorf("unexpected device %s", h)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(want.interfaces)) {
		if !maps.Equal(got.interfaces[k], want.interfaces[k]) {
			t.Errorf("interface %s = %v, want %v", k, got.interfaces[k], want.interfaces[k])
		}
	}
	for k := range got.interfaces {
		if _, ok := want.interfaces[k]; !ok {
			t.Errorf("unexpected interface %s", k)
		}
	}
	if !slices.Equal(got.links, want.links) {
		t.Errorf("links =\n  %s\nwant\n  %s", strings.Join(got.links, "\n  "), strings.Join(want.links, "\n  "))
	}
}

func iface(dev, name string, extra ...string) map[string]string {
	m := map[string]string{"device": dev, "name": name}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i]] = extra[i+1]
	}
	return m
}

func dev(typ, host, chassis, mgmt string) device {
	a := map[string]string{"hostname": host, "chassis-id": chassis}
	if mgmt != "" {
		a["management-address"] = mgmt
	}
	return device{typ, a}
}

func TestSNMPLLDPDiscovery(t *testing.T) {
	req.Verifies(t, "NETMAP-R29")

	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	port, agents := lab(t)
	const source = "snmp:lab"

	v2c := func(hops int) snmplldp.Config {
		return snmplldp.Config{
			Seeds:     []string{addrA},
			Port:      port,
			Version:   snmplldp.V2c,
			Community: snmptest.Community,
			Timeout:   300 * time.Millisecond,
			HopLimit:  hops,
			Source:    source,
		}
	}
	v3 := func(hops int) snmplldp.Config {
		cfg := v2c(hops)
		cfg.Version = snmplldp.V3
		cfg.Community = ""
		cfg.USM = snmplldp.USM{
			User:           snmptest.V3User,
			AuthProtocol:   snmplldp.SHA,
			AuthPassphrase: snmptest.V3Auth,
			PrivProtocol:   snmplldp.AES,
			PrivPassphrase: snmptest.V3Priv,
		}
		return cfg
	}
	counts := func() map[string]int64 {
		m := map[string]int64{}
		for k, a := range agents {
			m[k] = a.Requests.Load()
		}
		return m
	}
	discover := func(t *testing.T, cfg snmplldp.Config) (snmplldp.Result, map[string]int64) {
		t.Helper()
		before := counts()
		res, err := snmplldp.Discover(t.Context(), cfg)
		if err != nil {
			t.Fatalf("Discover: %v", err)
		}
		after := counts()
		for k := range after {
			after[k] -= before[k]
		}
		if _, err := merge.Compute(graph.New(reg), reg, res.Fragment); err != nil {
			t.Errorf("fragment does not merge into an empty graph: %v", err)
		}
		return res, after
	}

	devA := dev("router", "a.lab", "02:00:00:00:00:0a", addrA)
	devB := dev("switch", "b.lab", "02:00:00:00:00:0b", addrB)
	devN := dev("server", "n.lab", "n-chassis", "")
	hop0 := summary{
		devices: map[string]device{"a.lab": devA, "b.lab": devB, "n.lab": devN},
		interfaces: map[string]map[string]string{
			"a.lab/ge-0/0/1":  iface("a.lab", "ge-0/0/1"),
			"a.lab/ge-0/0/2":  iface("a.lab", "ge-0/0/2"),
			"b.lab/Ethernet1": iface("b.lab", "Ethernet1"),
			"n.lab/eth0":      iface("n.lab", "eth0", "mac-address", "02:00:00:00:01:01"),
		},
		links: []string{
			"a.lab/ge-0/0/1 -- b.lab/Ethernet1",
			"a.lab/ge-0/0/2 -- n.lab/eth0",
		},
	}
	hop1 := summary{
		devices: map[string]device{
			"a.lab": devA, "b.lab": devB, "n.lab": devN,
			"c.lab": dev("router", "c.lab", "02:00:00:00:00:0c", addrC),
			"d.lab": dev("server", "d.lab", "02:00:00:00:00:0d", addrD),
		},
		interfaces: map[string]map[string]string{
			"a.lab/ge-0/0/1":  iface("a.lab", "ge-0/0/1"),
			"a.lab/ge-0/0/2":  iface("a.lab", "ge-0/0/2"),
			"b.lab/Ethernet1": iface("b.lab", "Ethernet1"),
			"b.lab/Ethernet2": iface("b.lab", "Ethernet2"),
			"b.lab/Ethernet3": iface("b.lab", "Ethernet3"),
			"c.lab/xe-1":      iface("c.lab", "xe-1"),
			"d.lab/eth1":      iface("d.lab", "eth1"),
			"n.lab/eth0":      iface("n.lab", "eth0", "mac-address", "02:00:00:00:01:01"),
		},
		links: []string{
			"a.lab/ge-0/0/1 -- b.lab/Ethernet1",
			"a.lab/ge-0/0/2 -- n.lab/eth0",
			"b.lab/Ethernet2 -- c.lab/xe-1",
			"b.lab/Ethernet3 -- d.lab/eth1",
		},
	}
	hop2 := summary{
		devices:    maps.Clone(hop1.devices),
		interfaces: maps.Clone(hop1.interfaces),
		links: []string{
			"a.lab/ge-0/0/1 -- b.lab/Ethernet1",
			"a.lab/ge-0/0/2 -- n.lab/eth0",
			"b.lab/Ethernet2 -- c.lab/xe-1",
			"b.lab/Ethernet3 -- d.lab/eth1",
			"c.lab/xe-2 -- e.lab/eth0",
		},
	}
	hop2.devices["e.lab"] = dev("server", "e.lab", "e-chassis", "")
	hop2.interfaces["c.lab/xe-2"] = iface("c.lab", "xe-2")
	hop2.interfaces["e.lab/eth0"] = iface("e.lab", "eth0")

	t.Run("hop limit 0 polls only the seed", func(t *testing.T) {
		res, n := discover(t, v2c(0))
		summarise(t, res.Fragment, source).check(t, hop0)
		if len(res.Errors) != 0 {
			t.Errorf("errors: %v", res.Errors)
		}
		if n["b"] != 0 || n["c"] != 0 || n["d"] != 0 {
			t.Errorf("requests to b, c, d = %d, %d, %d; want none", n["b"], n["c"], n["d"])
		}
	})

	t.Run("hop limit 1 finds a and b but does not walk c", func(t *testing.T) {
		res, n := discover(t, v2c(1))
		summarise(t, res.Fragment, source).check(t, hop1)
		if len(res.Errors) != 0 {
			t.Errorf("errors: %v", res.Errors)
		}
		if n["a"] == 0 || n["b"] == 0 {
			t.Errorf("requests to a, b = %d, %d; want both polled", n["a"], n["b"])
		}
		if n["c"] != 0 || n["d"] != 0 {
			t.Errorf("requests to c, d = %d, %d; want none", n["c"], n["d"])
		}
	})

	hopLimit2 := func(t *testing.T, cfg snmplldp.Config) {
		res, n := discover(t, cfg)
		summarise(t, res.Fragment, source).check(t, hop2)
		if n["c"] == 0 {
			t.Error("c was not polled")
		}
		if len(res.Errors) != 1 || res.Errors[0].Address != addrD {
			t.Fatalf("errors = %v, want one for %s", res.Errors, addrD)
		}
		var de snmplldp.DeviceError
		if !errors.As(error(res.Errors[0]), &de) || !strings.Contains(strings.ToLower(de.Error()), "timeout") {
			t.Errorf("error for %s = %v, want a timeout", addrD, res.Errors[0])
		}
	}
	t.Run("hop limit 2 finds all, v2c", func(t *testing.T) { hopLimit2(t, v2c(2)) })
	t.Run("hop limit 2 finds all, v3 authPriv", func(t *testing.T) { hopLimit2(t, v3(2)) })

	t.Run("wrong credentials fail per device", func(t *testing.T) {
		cfg := v2c(2)
		cfg.Community = "wrong"
		res, _ := discover(t, cfg)
		if len(res.Fragment.Nodes) != 0 || len(res.Errors) != 1 || res.Errors[0].Address != addrA {
			t.Errorf("result = %d nodes, errors %v; want no nodes and one error for %s", len(res.Fragment.Nodes), res.Errors, addrA)
		}

		cfg = v3(2)
		cfg.USM.PrivPassphrase = "not-the-passphrase"
		res, _ = discover(t, cfg)
		if len(res.Fragment.Nodes) != 0 || len(res.Errors) != 1 {
			t.Errorf("v3 with a wrong passphrase: %d nodes, errors %v; want no nodes and one error", len(res.Fragment.Nodes), res.Errors)
		}
	})

	t.Run("progress counts the devices polled and waiting", func(t *testing.T) {
		cfg := v2c(2)
		var seen []discovery.Progress
		cfg.Progress = func(p discovery.Progress) { seen = append(seen, p) }
		discover(t, cfg)
		if len(seen) < 2 || seen[0].Visited != 0 || seen[0].Total != 1 {
			t.Fatalf("progress = %+v, want it to start at 0 of 1", seen)
		}
		for i := 1; i < len(seen); i++ {
			if seen[i].Visited < seen[i-1].Visited || seen[i].Visited > seen[i].Total {
				t.Errorf("progress %d = %+v after %+v", i, seen[i], seen[i-1])
			}
		}
		last := seen[len(seen)-1]
		if last.Visited != 4 || last.Total != 4 || len(last.Errors) != 1 || last.Errors[0].Address != addrD {
			t.Errorf("last progress = %+v, want 4 of 4 visited and the error for %s", last, addrD)
		}
	})

	t.Run("max devices stops the walk", func(t *testing.T) {
		cfg := v2c(2)
		cfg.MaxDevices = 2
		res, n := discover(t, cfg)
		summarise(t, res.Fragment, source).check(t, hop1)
		if n["c"] != 0 || n["d"] != 0 {
			t.Errorf("requests to c, d = %d, %d; want none", n["c"], n["d"])
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := snmplldp.Discover(ctx, v2c(2))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Discover = %v, want context.Canceled", err)
		}
	})
}

func TestConfigValidation(t *testing.T) {
	ok := snmplldp.Config{Seeds: []string{"192.0.2.1"}, Version: snmplldp.V2c, Community: "public"}
	v3 := ok
	v3.Version = snmplldp.V3
	v3.USM = snmplldp.USM{User: "u", AuthProtocol: snmplldp.SHA256, AuthPassphrase: "aaaaaaaa", PrivProtocol: snmplldp.AES256, PrivPassphrase: "pppppppp"}
	cases := map[string]func(*snmplldp.Config){
		"no seed":                    func(c *snmplldp.Config) { c.Seeds = nil },
		"no version":                 func(c *snmplldp.Config) { c.Version = "" },
		"v2c without community":      func(c *snmplldp.Config) { c.Community = "" },
		"negative hop limit":         func(c *snmplldp.Config) { c.HopLimit = -1 },
		"v3 without user":            func(c *snmplldp.Config) { *c = v3; c.USM.User = "" },
		"v3 unknown auth":            func(c *snmplldp.Config) { *c = v3; c.USM.AuthProtocol = "SHA1024" },
		"v3 priv without auth":       func(c *snmplldp.Config) { *c = v3; c.USM.AuthProtocol = snmplldp.NoAuth },
		"v3 auth without passphrase": func(c *snmplldp.Config) { *c = v3; c.USM.AuthPassphrase = "" },
	}
	for name, mutate := range cases {
		cfg := ok
		mutate(&cfg)
		cfg.Dial = func(context.Context, snmplldp.Config, string) (snmplldp.Client, error) {
			t.Fatalf("%s: Dial called for an invalid config", name)
			return nil, nil
		}
		if _, err := snmplldp.Discover(t.Context(), cfg); !errors.Is(err, snmplldp.ErrConfig) {
			t.Errorf("%s: Discover = %v, want ErrConfig", name, err)
		}
	}
}
