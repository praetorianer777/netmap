package netplan_test

import (
	"cmp"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const source = "netplan:web01"

func TestNetplanImporter(t *testing.T) {
	req.Verifies(t, "NETMAP-R25")

	imp, ok := importer.Default().Get("netplan")
	if !ok {
		t.Fatal("netplan importer is not registered")
	}
	input, err := os.ReadFile("testdata/web01.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got := imp.Detect(input); got < 0.5 {
		t.Errorf("Detect(web01.yaml) = %v; want high confidence", got)
	}

	frag, err := importer.ImportFor(imp, input, source, source)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}

	for _, n := range frag.Nodes {
		if len(n.Attrs) == 0 {
			t.Errorf("node %q has no attributes", n.Node.ID)
		}
		for _, a := range n.Attrs {
			if a.State != graph.Intended || a.Source != source {
				t.Errorf("node %q attribute %q: state %q source %q; want intended from %q", n.Node.ID, a.Name, a.State, a.Source, source)
			}
		}
	}

	servers := nodesOfType(frag, "server")
	if len(servers) != 1 {
		t.Fatalf("got %d server nodes; want 1", len(servers))
	}
	if got := attrs(servers[0]); !reflect.DeepEqual(got, map[string]string{"hostname": source}) {
		t.Errorf("server attributes = %v; want hostname %q", got, source)
	}

	ifaces := map[string]map[string]string{}
	ifaceID := map[string]graph.ID{}
	for _, n := range nodesOfType(frag, "interface") {
		a := attrs(n)
		ifaces[a["name"]] = a
		ifaceID[a["name"]] = n.Node.ID
	}
	wantIfaces := map[string]map[string]string{
		"mgmt0":   {"device": source, "name": "mgmt0", "kind": "ethernet", "mac-address": "3c:ec:ef:10:20:01"},
		"data1":   {"device": source, "name": "data1", "kind": "ethernet", "mac-address": "3c:ec:ef:10:20:02"},
		"data2":   {"device": source, "name": "data2", "kind": "ethernet", "mac-address": "3c:ec:ef:10:20:03"},
		"bond0":   {"device": source, "name": "bond0", "kind": "bond", "mac-address": "3c:ec:ef:10:20:02"},
		"br0":     {"device": source, "name": "br0", "kind": "bridge"},
		"br0.100": {"device": source, "name": "br0.100", "kind": "vlan"},
		"vxlan42": {"device": source, "name": "vxlan42", "kind": "tunnel"},
	}
	if !reflect.DeepEqual(ifaces, wantIfaces) {
		t.Errorf("interfaces =\n%v\nwant\n%v", ifaces, wantIfaces)
	}

	addrs := map[string]map[string]string{}
	addrOn := map[string]string{}
	nameOf := map[graph.ID]string{}
	for name, id := range ifaceID {
		nameOf[id] = name
	}
	for _, n := range nodesOfType(frag, "ip-address") {
		if n.Node.Layer != graph.L3 {
			t.Errorf("address node %q on layer %q; want l3", n.Node.ID, n.Node.Layer)
		}
		a := attrs(n)
		addrs[a["address"]] = a
		for _, r := range frag.RidesOver {
			if r.Upper == n.Node.ID {
				addrOn[a["address"]] = nameOf[r.Lower]
			}
		}
	}
	wantAddrs := map[string]map[string]string{
		"10.0.0.21":        {"network": "default", "vrf": "default", "address": "10.0.0.21", "prefix": "10.0.0.0/24"},
		"2001:db8:0:1::21": {"network": "default", "vrf": "default", "address": "2001:db8:0:1::21", "prefix": "2001:db8:0:1::/64"},
		"192.0.2.21":       {"network": "default", "vrf": "default", "address": "192.0.2.21", "prefix": "192.0.2.0/24"},
		"2001:db8:100::21": {"network": "default", "vrf": "default", "address": "2001:db8:100::21", "prefix": "2001:db8:100::/64"},
		"198.51.100.21":    {"network": "default", "vrf": "default", "address": "198.51.100.21", "prefix": "198.51.100.0/24"},
	}
	if !reflect.DeepEqual(addrs, wantAddrs) {
		t.Errorf("addresses =\n%v\nwant\n%v", addrs, wantAddrs)
	}
	wantAddrOn := map[string]string{
		"10.0.0.21":        "mgmt0",
		"2001:db8:0:1::21": "mgmt0",
		"192.0.2.21":       "br0.100",
		"2001:db8:100::21": "br0.100",
		"198.51.100.21":    "vxlan42",
	}
	if !reflect.DeepEqual(addrOn, wantAddrOn) {
		t.Errorf("addresses ride over %v; want %v", addrOn, wantAddrOn)
	}

	var rides [][2]string
	for _, r := range frag.RidesOver {
		if up, ok := nameOf[r.Upper]; ok {
			rides = append(rides, [2]string{up, nameOf[r.Lower]})
		}
	}
	slices.SortFunc(rides, func(a, b [2]string) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	wantRides := [][2]string{
		{"bond0", "data1"},
		{"bond0", "data2"},
		{"br0", "bond0"},
		{"br0.100", "br0"},
		{"vxlan42", "br0.100"},
	}
	if !reflect.DeepEqual(rides, wantRides) {
		t.Errorf("interface rides-over = %v; want %v", rides, wantRides)
	}

	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	if err := apply(graph.New(reg), frag); err != nil {
		t.Errorf("fragment does not fit the built-in types: %v", err)
	}

	again, err := importer.ImportFor(imp, input, source, source)
	if err != nil || !reflect.DeepEqual(again, frag) {
		t.Errorf("second Import differs from the first (err %v)", err)
	}

	t.Run("detect", func(t *testing.T) {
		negative := map[string]string{
			"empty":          "",
			"not yaml":       "network: [version: 2\n  ethernets",
			"version 1":      "network:\n  version: 1\n  config:\n    - type: physical\n      name: eth0\n",
			"no devices":     "network:\n  version: 2\n  renderer: networkd\n",
			"only wifis":     "network:\n  version: 2\n  wifis:\n    wlan0:\n      dhcp4: true\n",
			"other yaml":     "apiVersion: v1\nkind: Pod\nmetadata:\n  name: network\n",
			"network scalar": "network: eth0\n",
			"binary":         "\x00\xff\xfe network",
		}
		for name, in := range negative {
			if got := imp.Detect([]byte(in)); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
		}
		positive := map[string]string{
			"one ethernet": "network:\n  version: 2\n  ethernets:\n    eth0:\n      dhcp4: true\n",
			"one bridge":   "network:\n  version: 2\n  bridges:\n    br0: {}\n",
		}
		for name, in := range positive {
			if got := imp.Detect([]byte(in)); got < 0.5 {
				t.Errorf("Detect(%s) = %v; want high confidence", name, got)
			}
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		bad := map[string]string{
			"not yaml":            "network: [version: 2\n  ethernets",
			"no network":          "other: 1\n",
			"version 1":           "network:\n  version: 1\n",
			"bad address":         "network:\n  version: 2\n  ethernets:\n    eth0:\n      addresses: [10.0.0.300/24]\n",
			"address without len": "network:\n  version: 2\n  ethernets:\n    eth0:\n      addresses: [10.0.0.1]\n",
			"bad mac":             "network:\n  version: 2\n  ethernets:\n    eth0:\n      macaddress: nope\n",
			"undefined member":    "network:\n  version: 2\n  bonds:\n    bond0:\n      interfaces: [eth9]\n",
			"vlan without link":   "network:\n  version: 2\n  vlans:\n    v100:\n      id: 100\n",
			"id in two sections":  "network:\n  version: 2\n  ethernets:\n    x: {}\n  bridges:\n    x: {}\n",
		}
		for name, in := range bad {
			if _, err := importer.ImportFor(imp, []byte(in), source, source); !errors.Is(err, netplan.ErrInvalid) {
				t.Errorf("Import(%s) error = %v; want ErrInvalid", name, err)
			}
			if _, err := imp.Import([]byte(in), source); !errors.Is(err, netplan.ErrInvalid) {
				t.Errorf("Import(%s) without host error = %v; want ErrInvalid before a missing host", name, err)
			}
		}
	})

	t.Run("host", func(t *testing.T) {
		if _, err := imp.Import(input, source); !errors.Is(err, importer.ErrHostNeeded) {
			t.Errorf("Import without host error = %v; want ErrHostNeeded", err)
		}
		frag, err := importer.ImportFor(imp, input, source, "db02")
		if err != nil {
			t.Fatalf("Import with host db02: %v", err)
		}
		servers := nodesOfType(frag, "server")
		if len(servers) != 1 || attrs(servers[0])["hostname"] != "db02" {
			t.Errorf("servers = %+v; want one with hostname db02", servers)
		}
		for _, n := range nodesOfType(frag, "interface") {
			if got := attrs(n)["device"]; got != "db02" {
				t.Errorf("interface %q has device %q; want db02", n.Node.ID, got)
			}
		}
	})
}

func nodesOfType(f importer.Fragment, typ string) []importer.NodeEntry {
	var out []importer.NodeEntry
	for _, n := range f.Nodes {
		if n.Node.Type == typ {
			out = append(out, n)
		}
	}
	return out
}

func attrs(n importer.NodeEntry) map[string]string {
	m := map[string]string{}
	for _, a := range n.Attrs {
		m[a.Name] = a.Value
	}
	return m
}

// apply adds the fragment to g as the merge engine would into an empty
// graph, so the graph's own checks prove the fragment fits the types.
func apply(g *graph.Graph, f importer.Fragment) error {
	for _, n := range f.Nodes {
		if err := g.AddNode(n.Node, n.Attrs...); err != nil {
			return err
		}
	}
	for _, l := range f.Links {
		if err := g.AddLink(l.Link, l.Attrs...); err != nil {
			return err
		}
	}
	for _, r := range f.RidesOver {
		if err := g.AddRidesOver(r.Upper, r.Lower, "user:test"); err != nil {
			return err
		}
	}
	return nil
}
