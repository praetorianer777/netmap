package iproute2_test

import (
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestIproute2AddressesOfVrfMembers(t *testing.T) {
	req.Verifies(t, "NETMAP-R138")

	imp, ok := importer.Default().Get("iproute2")
	if !ok {
		t.Fatal("iproute2 importer is not registered")
	}
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	input := []byte(`[
		{"ifindex":2,"ifname":"eth0","link_type":"ether","promiscuity":0,
		 "addr_info":[{"family":"inet","local":"192.0.2.10","prefixlen":24}]},
		{"ifindex":3,"ifname":"blue","link_type":"ether","promiscuity":0,"linkinfo":{"info_kind":"vrf","info_data":{"table":10}}},
		{"ifindex":4,"ifname":"red","link_type":"ether","promiscuity":0,"linkinfo":{"info_kind":"vrf","info_data":{"table":20}}},
		{"ifindex":5,"ifname":"eth1","master":"blue","link_type":"ether","promiscuity":0,
		 "linkinfo":{"info_slave_kind":"vrf","info_slave_data":{"table":10}},
		 "addr_info":[{"family":"inet","local":"203.0.113.1","prefixlen":24},
		              {"family":"inet6","local":"2001:db8:10::1","prefixlen":64},
		              {"family":"inet6","local":"fe80::1","prefixlen":64}]},
		{"ifindex":6,"ifname":"eth2","master":"red","link_type":"ether","promiscuity":0,
		 "addr_info":[{"family":"inet","local":"203.0.113.1","prefixlen":24}]},
		{"ifindex":7,"ifname":"br0","link_type":"ether","promiscuity":0,"linkinfo":{"info_kind":"bridge"}},
		{"ifindex":8,"ifname":"eth3","master":"br0","link_type":"ether","promiscuity":0,
		 "addr_info":[{"family":"inet","local":"198.51.100.3","prefixlen":24}]},
		{"ifindex":9,"ifname":"eth4","master":"elsewhere","link_type":"ether","promiscuity":0,
		 "addr_info":[{"family":"inet","local":"198.51.100.4","prefixlen":24}]}]`)
	frag, err := importer.ImportFor(imp, input, source, source)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}

	type addr struct{ vrf, iface string }
	got := map[string]addr{}
	nameOf := map[graph.ID]string{}
	for _, n := range nodesOfType(frag, "interface") {
		nameOf[n.Node.ID] = attrs(n)["name"]
	}
	for _, n := range nodesOfType(frag, "ip-address") {
		a := attrs(n)
		var on string
		for _, r := range frag.RidesOver {
			if r.Upper == n.Node.ID {
				on = nameOf[r.Lower]
			}
		}
		got[a["address"]+"@"+on] = addr{a["vrf"], on}
	}
	want := map[string]addr{
		"192.0.2.10@eth0":     {"default", "eth0"},
		"203.0.113.1@eth1":    {"blue", "eth1"},
		"2001:db8:10::1@eth1": {"blue", "eth1"},
		"203.0.113.1@eth2":    {"red", "eth2"},
		"198.51.100.3@eth3":   {"default", "eth3"},
		"198.51.100.4@eth4":   {"default", "eth4"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("addresses =\n%v\nwant\n%v", got, want)
	}

	g := graph.New(reg)
	mergeInto(t, g, reg, frag)
	var inGraph int
	for _, n := range g.Nodes() {
		if n.Type == "ip-address" {
			inGraph++
		}
	}
	if inGraph != len(want) {
		t.Errorf("graph holds %d addresses; want %d, the same address in blue and red apart", inGraph, len(want))
	}

	t.Run("without -d", func(t *testing.T) {
		frag, err := importer.ImportFor(imp, []byte(`[
			{"ifindex":3,"ifname":"blue","link_type":"ether"},
			{"ifindex":5,"ifname":"eth1","master":"blue","link_type":"ether",
			 "addr_info":[{"family":"inet","local":"203.0.113.1","prefixlen":24}]}]`), source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		addrs := nodesOfType(frag, "ip-address")
		if len(addrs) != 1 || attrs(addrs[0])["vrf"] != "default" {
			t.Errorf("addresses = %v; want 203.0.113.1 in vrf default, as nothing names blue a VRF", addrs)
		}
	})
}
