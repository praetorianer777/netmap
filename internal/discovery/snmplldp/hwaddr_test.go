package snmplldp_test

import (
	"maps"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/discovery/snmplldp"
	"github.com/praetorianer777/netmap/internal/discovery/snmplldp/snmptest"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestDiscoveryKeepsNonMACPortAddressesApart(t *testing.T) {
	req.Verifies(t, "NETMAP-R125")

	const (
		addr       = "127.0.0.31"
		firewire   = "00:11:06:00:00:00:1a:2b"
		infiniband = "00:00:01:07:fe:80:00:00:00:00:00:00:00:02:c9:03:00:0e:b3:11"
		ethernet   = "02:00:00:00:01:01"
	)
	port, agents := snmptest.Start(t, []string{addr})
	var m snmptest.MIB
	m.Local("h.lab", "02:00:00:00:00:31", snmptest.CapRouter)
	m.Port(1, "p1", "")
	m.Port(2, "p2", "")
	m.Port(3, "p3", "")
	m.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 7, Chassis: []byte("fw"), PortSubtype: 3, Port: snmptest.MACBytes(firewire), PortDesc: "fw0", SysName: "fw.lab"})
	m.Remote(0, 2, 2, snmptest.Remote{ChassisSubtype: 7, Chassis: []byte("ib"), PortSubtype: 3, Port: snmptest.MACBytes(infiniband), PortDesc: "ib0", SysName: "ib.lab"})
	m.Remote(0, 3, 3, snmptest.Remote{ChassisSubtype: 7, Chassis: []byte("eth"), PortSubtype: 3, Port: snmptest.MACBytes(ethernet), PortDesc: "eth0", SysName: "eth.lab"})
	agents[0].Set(m.Vars)

	const source = "snmp:hw"
	res, err := snmplldp.Discover(t.Context(), snmplldp.Config{
		Seeds: []string{addr}, Port: port, Version: snmplldp.V2c, Community: snmptest.Community,
		Timeout: 300 * time.Millisecond, Source: source,
	})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	got := summarise(t, res.Fragment, source).interfaces
	for key, want := range map[string]map[string]string{
		"fw.lab/fw0":   iface("fw.lab", "fw0", "hardware-address", firewire),
		"ib.lab/ib0":   iface("ib.lab", "ib0", "hardware-address", infiniband),
		"eth.lab/eth0": iface("eth.lab", "eth0", "mac-address", ethernet),
	} {
		if !maps.Equal(got[key], want) {
			t.Errorf("interface %s = %v, want %v", key, got[key], want)
		}
	}

	reg, err := types.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(reg)
	p, err := merge.Compute(g, reg, res.Fragment)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if err := merge.Apply(g, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
}
