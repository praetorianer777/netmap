package merge_test

import (
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	_ "github.com/praetorianer777/netmap/internal/importer/iproute2"
	_ "github.com/praetorianer777/netmap/internal/importer/lldpd"
	_ "github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const (
	infiniband = "00:00:01:07:fe:80:00:00:00:00:00:00:00:02:c9:03:00:0e:b3:11"
	firewire   = "00:11:06:00:00:00:1a:2b"
	ethernet   = "0a:00:00:00:00:01"
)

func TestNonMACHardwareAddressesKeptApart(t *testing.T) {
	req.Verifies(t, "NETMAP-R125")

	reg, err := types.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		importer, input string
		want            map[string]map[string]string
	}{
		{"iproute2", `[
			{"ifindex":2,"ifname":"eth0","link_type":"ether","address":"` + ethernet + `"},
			{"ifindex":3,"ifname":"ib0","link_type":"infiniband","address":"` + infiniband + `"},
			{"ifindex":4,"ifname":"fw0","link_type":"ieee1394","address":"` + firewire + `"}]`,
			map[string]map[string]string{
				"eth0": {"mac-address": ethernet},
				"ib0":  {"hardware-address": infiniband},
				"fw0":  {"hardware-address": firewire},
			}},
		{"lldpd", `{"lldp": {"interface": {
			"ib0": {"chassis": {"nb1": {"id": {"type": "local", "value": "NB1"}}},
			        "port": {"id": {"type": "mac", "value": "` + infiniband + `"}, "descr": "ib1"}},
			"eth0": {"chassis": {"nb2": {"id": {"type": "local", "value": "NB2"}}},
			        "port": {"id": {"type": "mac", "value": "` + ethernet + `"}, "descr": "eth9"}}}}}`,
			map[string]map[string]string{
				"ib1":  {"hardware-address": infiniband},
				"eth9": {"mac-address": ethernet},
			}},
		{"netplan", `network:
  version: 2
  ethernets:
    ib0:
      match:
        macaddress: "` + infiniband + `"
    eth0:
      macaddress: "` + ethernet + `"
`,
			map[string]map[string]string{
				"ib0":  {"hardware-address": infiniband},
				"eth0": {"mac-address": ethernet},
			}},
	}
	for _, c := range cases {
		t.Run(c.importer, func(t *testing.T) {
			imp, ok := importer.Default().Get(c.importer)
			if !ok {
				t.Fatalf("importer %s is not registered", c.importer)
			}
			frag, err := importer.ImportFor(imp, []byte(c.input), "test", "host1")
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			g := graph.New(reg)
			p, err := merge.Compute(g, reg, frag)
			if err != nil {
				t.Fatalf("Compute: %v", err)
			}
			if err := merge.Apply(g, p); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			got := map[string]map[string]string{}
			for _, n := range g.Nodes() {
				if n.Type != "interface" {
					continue
				}
				name, _ := g.Attr(n.ID, graph.Intended, "name")
				if name.Value == "" {
					name, _ = g.Attr(n.ID, graph.Observed, "name")
				}
				hw := map[string]string{}
				for _, a := range []string{"mac-address", "hardware-address"} {
					for _, s := range []graph.State{graph.Intended, graph.Observed} {
						if v, ok := g.Attr(n.ID, s, a); ok {
							hw[a] = v.Value
						}
					}
				}
				if len(hw) > 0 {
					got[name.Value] = hw
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("hardware addresses by interface = %v, want %v", got, c.want)
			}
		})
	}
}
