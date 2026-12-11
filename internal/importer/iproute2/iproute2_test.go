package iproute2_test

import (
	"cmp"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/iproute2"
	"github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const source = "iproute2:web01"

func TestIproute2Importer(t *testing.T) {
	req.Verifies(t, "NETMAP-R26")

	imp, ok := importer.Default().Get("iproute2")
	if !ok {
		t.Fatal("iproute2 importer is not registered")
	}
	addrInput := readFile(t, "testdata/web01-addr.json")
	linkInput := readFile(t, "testdata/web01-link.json")
	netplanInput := readFile(t, "../netplan/testdata/web01.yaml")
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}

	wantAddrs := map[string]map[string]string{
		"10.0.0.21":        {"network": "default", "vrf": "default", "address": "10.0.0.21", "prefix": "10.0.0.0/24"},
		"2001:db8:0:1::21": {"network": "default", "vrf": "default", "address": "2001:db8:0:1::21", "prefix": "2001:db8:0:1::/64"},
		"192.0.2.21":       {"network": "default", "vrf": "default", "address": "192.0.2.21", "prefix": "192.0.2.0/24"},
		"2001:db8:100::21": {"network": "default", "vrf": "default", "address": "2001:db8:100::21", "prefix": "2001:db8:100::/64"},
		"198.51.100.21":    {"network": "default", "vrf": "default", "address": "198.51.100.21", "prefix": "198.51.100.0/24"},
	}
	wantAddrOn := map[string]string{
		"10.0.0.21":        "mgmt0",
		"2001:db8:0:1::21": "mgmt0",
		"192.0.2.21":       "br0.100",
		"2001:db8:100::21": "br0.100",
		"198.51.100.21":    "vxlan42",
	}
	wantRides := [][2]string{
		{"bond0", "data1"},
		{"bond0", "data2"},
		{"br0", "bond0"},
		{"br0.100", "br0"},
	}

	t.Run("ip -j -d addr", func(t *testing.T) {
		frag := importFile(t, imp, addrInput)
		got := summarise(t, frag)
		iface := func(name, kind, mac, enabled, state string) map[string]string {
			m := map[string]string{"device": source, "name": name, "kind": kind, "enabled": enabled, "oper-state": state}
			if mac != "" {
				m["mac-address"] = mac
			}
			return m
		}
		wantIfaces := map[string]map[string]string{
			"lo":      iface("lo", "loopback", "", "true", "unknown"),
			"mgmt0":   iface("mgmt0", "ethernet", "3c:ec:ef:10:20:01", "true", "up"),
			"data1":   iface("data1", "ethernet", "3c:ec:ef:10:20:02", "true", "up"),
			"data2":   iface("data2", "ethernet", "3c:ec:ef:10:20:03", "true", "up"),
			"eno3":    iface("eno3", "ethernet", "3c:ec:ef:10:20:04", "false", "down"),
			"bond0":   iface("bond0", "bond", "3c:ec:ef:10:20:02", "true", "up"),
			"br0":     iface("br0", "bridge", "3c:ec:ef:10:20:02", "true", "up"),
			"br0.100": iface("br0.100", "vlan", "3c:ec:ef:10:20:02", "true", "up"),
			"vxlan42": iface("vxlan42", "tunnel", "b2:7e:4c:91:0a:3d", "true", "unknown"),
		}
		if !reflect.DeepEqual(got.ifaces, wantIfaces) {
			t.Errorf("interfaces =\n%v\nwant\n%v", got.ifaces, wantIfaces)
		}
		if !reflect.DeepEqual(got.addrs, wantAddrs) {
			t.Errorf("addresses =\n%v\nwant\n%v", got.addrs, wantAddrs)
		}
		if !reflect.DeepEqual(got.addrOn, wantAddrOn) {
			t.Errorf("addresses ride over %v; want %v", got.addrOn, wantAddrOn)
		}
		if !reflect.DeepEqual(got.rides, wantRides) {
			t.Errorf("interface rides-over = %v; want %v", got.rides, wantRides)
		}
		if err := apply(graph.New(reg), frag); err != nil {
			t.Errorf("fragment does not fit the built-in types: %v", err)
		}
		again, err := importer.ImportFor(imp, addrInput, source, source)
		if err != nil || !reflect.DeepEqual(again, frag) {
			t.Errorf("second Import differs from the first (err %v)", err)
		}
	})

	t.Run("ip -j link", func(t *testing.T) {
		frag := importFile(t, imp, linkInput)
		got := summarise(t, frag)
		iface := func(name, mac, enabled, state string) map[string]string {
			return map[string]string{"device": source, "name": name, "mac-address": mac, "enabled": enabled, "oper-state": state}
		}
		wantIfaces := map[string]map[string]string{
			"lo":      {"device": source, "name": "lo", "kind": "loopback", "enabled": "true", "oper-state": "unknown"},
			"mgmt0":   iface("mgmt0", "3c:ec:ef:10:20:01", "true", "up"),
			"data1":   iface("data1", "3c:ec:ef:10:20:02", "true", "up"),
			"data2":   iface("data2", "3c:ec:ef:10:20:03", "true", "up"),
			"eno3":    iface("eno3", "3c:ec:ef:10:20:04", "false", "down"),
			"bond0":   iface("bond0", "3c:ec:ef:10:20:02", "true", "up"),
			"br0":     iface("br0", "3c:ec:ef:10:20:02", "true", "up"),
			"br0.100": iface("br0.100", "3c:ec:ef:10:20:02", "true", "up"),
			"vxlan42": iface("vxlan42", "b2:7e:4c:91:0a:3d", "true", "unknown"),
		}
		if !reflect.DeepEqual(got.ifaces, wantIfaces) {
			t.Errorf("interfaces =\n%v\nwant\n%v", got.ifaces, wantIfaces)
		}
		if len(got.addrs) != 0 {
			t.Errorf("addresses = %v; want none", got.addrs)
		}
		if !reflect.DeepEqual(got.rides, wantRides) {
			t.Errorf("interface rides-over = %v; want %v", got.rides, wantRides)
		}
		if err := apply(graph.New(reg), frag); err != nil {
			t.Errorf("fragment does not fit the built-in types: %v", err)
		}
	})

	t.Run("detect", func(t *testing.T) {
		for name, in := range map[string][]byte{"addr": addrInput, "link": linkInput} {
			if got := imp.Detect(in); got < 0.5 {
				t.Errorf("Detect(%s) = %v; want high confidence", name, got)
			}
			m, err := importer.Detect(in)
			if err != nil || m.Importer.Name() != iproute2.Name {
				t.Errorf("importer.Detect(%s) = %v, %v; want iproute2", name, m.Importer, err)
			}
			if got := (netplan.Importer{}).Detect(in); got != importer.None {
				t.Errorf("netplan Detect(%s) = %v; want None", name, got)
			}
		}
		if got := imp.Detect(netplanInput); got != importer.None {
			t.Errorf("Detect(netplan web01.yaml) = %v; want None", got)
		}
		if m, err := importer.Detect(netplanInput); err != nil || m.Importer.Name() != netplan.Name {
			t.Errorf("importer.Detect(netplan web01.yaml) = %v, %v; want netplan", m.Importer, err)
		}

		negative := map[string]string{
			"empty":            "",
			"empty array":      "[]",
			"only empty":       "[{},{}]",
			"object":           `{"ifname":"eth0","ifindex":2}`,
			"not json":         `[{"ifname":"eth0",`,
			"no ifindex":       `[{"ifname":"eth0"}]`,
			"no ifname":        `[{"ifindex":2}]`,
			"one entry lacks":  `[{"ifname":"eth0","ifindex":2},{"name":"x"}]`,
			"array of strings": `["eth0"]`,
			"ip -j route":      `[{"dst":"default","gateway":"10.0.0.1","dev":"mgmt0","flags":[]}]`,
			"yaml list":        "- ifname: eth0\n  ifindex: 2\n",
			"binary":           "\x00\xff[",
		}
		for name, in := range negative {
			if got := imp.Detect([]byte(in)); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
		}
		positive := map[string]string{
			"one link":       `[{"ifindex":1,"ifname":"lo"}]`,
			"ip -j -4 addr":  ` [{},{"ifindex":2,"ifname":"eth0","addr_info":[]}] `,
			"unknown fields": `[{"ifindex":2,"ifname":"eth0","future":{"x":[1,2]}}]`,
		}
		for name, in := range positive {
			if got := imp.Detect([]byte(in)); got < 0.5 {
				t.Errorf("Detect(%s) = %v; want high confidence", name, got)
			}
		}
	})

	t.Run("tolerated input", func(t *testing.T) {
		frag, err := importer.ImportFor(imp, []byte(`[{},
			{"ifindex":2,"ifname":"eth0","link_type":"ether","address":"0a:00:00:00:00:01","future":[1],
			 "addr_info":[{"family":"inet","local":"192.0.2.5","prefixlen":24},
			              {"family":"inet","local":"169.254.1.1","prefixlen":16},
			              {"family":"mpls","local":"x"}]}]`), source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		got := summarise(t, frag)
		if want := map[string]string{"device": source, "name": "eth0", "mac-address": "0a:00:00:00:00:01"}; !reflect.DeepEqual(got.ifaces["eth0"], want) {
			t.Errorf("eth0 = %v; want %v", got.ifaces["eth0"], want)
		}
		if len(got.addrs) != 1 || got.addrs["192.0.2.5"] == nil {
			t.Errorf("addresses = %v; want only 192.0.2.5", got.addrs)
		}

		frag, err = importer.ImportFor(imp, []byte(`[
			{"ifindex":3,"ifname":"veth0","link":"veth1","link_type":"ether","flags":["UP"]},
			{"ifindex":4,"ifname":"veth1","link":"veth0","link_type":"ether","flags":["UP"]},
			{"ifindex":5,"ifname":"macvlan0","link":"eth9","link_type":"ether","flags":["UP"]},
			{"ifindex":6,"ifname":"wg0","link_type":"none","address":"","flags":["UP"],"operstate":"UNKNOWN"}]`), source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		if err := apply(graph.New(reg), frag); err != nil {
			t.Errorf("veth pair or missing parent breaks the graph: %v", err)
		}
		if got := summarise(t, frag); len(got.rides) != 1 {
			t.Errorf("rides-over = %v; want the one of a veth pair only", got.rides)
		}

		frag, err = importer.ImportFor(imp, []byte(`[
			{"ifindex":7,"ifname":"blue","link_type":"ether","promiscuity":0,"linkinfo":{"info_kind":"vrf","info_data":{"table":10}}},
			{"ifindex":8,"ifname":"eth1","master":"blue","link_type":"ether","promiscuity":0,
			 "addr_info":[{"family":"inet","local":"203.0.113.1","prefixlen":24}]}]`), source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		got = summarise(t, frag)
		if got.ifaces["blue"]["kind"] != "vrf" || got.ifaces["eth1"]["kind"] != "ethernet" {
			t.Errorf("kinds = %q, %q; want vrf, ethernet", got.ifaces["blue"]["kind"], got.ifaces["eth1"]["kind"])
		}
		if len(got.rides) != 0 {
			t.Errorf("VRF member gave rides-over %v; want none", got.rides)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		bad := map[string]string{
			"empty":          "",
			"not json":       `[{"ifname":"eth0",`,
			"object":         `{"ifname":"eth0","ifindex":2}`,
			"null":           `null`,
			"null entry":     `[null]`,
			"string entry":   `["eth0"]`,
			"no ifname":      `[{"ifindex":2,"operstate":"UP"}]`,
			"wrong type":     `[{"ifname":7,"ifindex":2}]`,
			"twice":          `[{"ifname":"eth0","ifindex":2},{"ifname":"eth0","ifindex":3}]`,
			"bad address":    `[{"ifname":"eth0","ifindex":2,"addr_info":[{"family":"inet","local":"10.0.0.300","prefixlen":24}]}]`,
			"no prefixlen":   `[{"ifname":"eth0","ifindex":2,"addr_info":[{"family":"inet","local":"10.0.0.1"}]}]`,
			"prefix too big": `[{"ifname":"eth0","ifindex":2,"addr_info":[{"family":"inet","local":"10.0.0.1","prefixlen":33}]}]`,
		}
		for name, in := range bad {
			if _, err := importer.ImportFor(imp, []byte(in), source, source); !errors.Is(err, iproute2.ErrInvalid) {
				t.Errorf("Import(%s) error = %v; want ErrInvalid", name, err)
			}
		}
	})

	t.Run("merges with netplan", func(t *testing.T) {
		const host = "web01"
		g := graph.New(reg)
		intended, err := netplan.Importer{}.ImportHost(netplanInput, host, host)
		if err != nil {
			t.Fatalf("netplan Import: %v", err)
		}
		mergeInto(t, g, reg, intended)
		observed, err := importer.ImportFor(imp, addrInput, host, host)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		plan := mergeInto(t, g, reg, observed)

		var matched []string
		for _, c := range plan.Nodes {
			if !c.New && c.Node.Type == "interface" {
				name, _ := g.Attr(c.Node.ID, graph.Observed, "name")
				matched = append(matched, name.Value)
			}
		}
		slices.Sort(matched)
		if want := []string{"bond0", "br0", "br0.100", "data1", "data2", "mgmt0", "vxlan42"}; !reflect.DeepEqual(matched, want) {
			t.Errorf("iproute2 interfaces merged onto netplan's: %v; want %v", matched, want)
		}

		count := map[string]int{}
		for _, n := range g.Nodes() {
			count[n.Type]++
		}
		if want := map[string]int{"server": 1, "interface": 9, "ip-address": 5}; !reflect.DeepEqual(count, want) {
			t.Errorf("graph holds %v; want %v", count, want)
		}

		for _, c := range plan.Nodes {
			if c.Node.Type != "interface" || c.New {
				continue
			}
			for _, name := range []string{"device", "name", "kind"} {
				want, _ := g.Attr(c.Node.ID, graph.Intended, name)
				got, ok := g.Attr(c.Node.ID, graph.Observed, name)
				if !ok || got.Value != want.Value || want.Source != host || got.Source != host {
					t.Errorf("%s %s: intended %+v, observed %+v; want equal values from %q", c.Node.ID, name, want, got, host)
				}
			}
		}
		if d := slices.DeleteFunc(g.Drift(), func(d graph.Drift) bool { return d.Kind == graph.DriftNeverIntended }); len(d) != 0 {
			t.Errorf("Drift() = %+v; want only values netplan does not intend, netplan and the running state agree", d)
		}
	})
}

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func importFile(t *testing.T, imp importer.Importer, input []byte) importer.Fragment {
	t.Helper()
	frag, err := importer.ImportFor(imp, input, source, source)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	for _, n := range frag.Nodes {
		if len(n.Attrs) == 0 {
			t.Errorf("node %q has no attributes", n.Node.ID)
		}
		for _, a := range n.Attrs {
			if a.State != graph.Observed || a.Source != source {
				t.Errorf("node %q attribute %q: state %q source %q; want observed from %q", n.Node.ID, a.Name, a.State, a.Source, source)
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
	return frag
}

type summary struct {
	ifaces map[string]map[string]string
	addrs  map[string]map[string]string
	addrOn map[string]string
	rides  [][2]string
}

func summarise(t *testing.T, f importer.Fragment) summary {
	t.Helper()
	s := summary{ifaces: map[string]map[string]string{}, addrs: map[string]map[string]string{}, addrOn: map[string]string{}}
	nameOf := map[graph.ID]string{}
	for _, n := range nodesOfType(f, "interface") {
		a := attrs(n)
		s.ifaces[a["name"]] = a
		nameOf[n.Node.ID] = a["name"]
	}
	for _, n := range nodesOfType(f, "ip-address") {
		if n.Node.Layer != graph.L3 {
			t.Errorf("address node %q on layer %q; want l3", n.Node.ID, n.Node.Layer)
		}
		a := attrs(n)
		s.addrs[a["address"]] = a
		for _, r := range f.RidesOver {
			if r.Upper == n.Node.ID {
				s.addrOn[a["address"]] = nameOf[r.Lower]
			}
		}
	}
	for _, r := range f.RidesOver {
		if up, ok := nameOf[r.Upper]; ok {
			s.rides = append(s.rides, [2]string{up, nameOf[r.Lower]})
		}
	}
	slices.SortFunc(s.rides, func(a, b [2]string) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	return s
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

func mergeInto(t *testing.T, g *graph.Graph, reg *types.Registry, f importer.Fragment) merge.Plan {
	t.Helper()
	p, err := merge.Compute(g, reg, f)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if err := merge.Apply(g, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return p
}

// apply adds the fragment to g as the merge engine would into an empty
// graph, so the graph's own checks prove the fragment fits the types.
func apply(g *graph.Graph, f importer.Fragment) error {
	for _, n := range f.Nodes {
		if err := g.AddNode(n.Node, n.Attrs...); err != nil {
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
