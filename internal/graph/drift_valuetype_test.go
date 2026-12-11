package graph_test

import (
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const driftTypes = `
types:
  - name: router
    kind: node
    layer: l3
    identity: [hostname]
    attributes:
      - {name: hostname}
      - {name: description, type: string}
      - {name: mtu, type: integer}
      - {name: shutdown, type: boolean}
      - {name: loopback, type: ip-address}
      - {name: network, type: ip-prefix}
      - {name: mac, type: mac-address}
  - name: cable
    kind: link
    layer: physical
    identity: [circuit-id]
    attributes:
      - {name: circuit-id}
      - {name: speed}
      - {name: peer, type: ip-address}
`

func identity(name, value string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Intended, Value: value, Source: "importer:netplan"}
}

func TestDriftComparesByValueType(t *testing.T) {
	req.Verifies(t, "NETMAP-R67")

	reg, err := types.Load(fstest.MapFS{"x.yaml": {Data: []byte(driftTypes)}})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id, attr, intended, observed string
		drift                        bool
	}{
		{"r1", "loopback", "2001:db8::1", "2001:0db8::0001", false},
		{"r1", "loopback", "2001:DB8::A", "2001:db8::a", false},
		{"r1", "loopback", "2001:db8:0:0:0:0:0:1", "2001:db8::1", false},
		{"r1", "loopback", "192.0.2.1", "192.0.2.1", false},
		{"r1", "loopback", "2001:db8::1", "2001:db8::2", true},
		{"r1", "loopback", "192.0.2.1", "::ffff:192.0.2.1", true},
		{"r1", "loopback", "fe80::1%eth0", "fe80::1%eth1", true},
		{"r1", "loopback", "fe80::1%eth0", "fe80::1", true},

		{"r1", "network", "2001:db8::/32", "2001:0db8:0000::/32", false},
		{"r1", "network", "10.0.0.0/24", "10.0.0.0/24", false},
		{"r1", "network", "10.0.0.0/24", "10.0.0.0/25", true},
		{"r1", "network", "10.0.0.1/24", "10.0.0.0/24", true},
		{"r1", "network", "10.0.0.0/24", "10.0.1.0/24", true},

		{"r1", "mac", "00:1A:2B:3C:4D:5E", "001a.2b3c.4d5e", false},
		{"r1", "mac", "00-1a-2b-3c-4d-5e", "00:1a:2b:3c:4d:5e", false},
		{"r1", "mac", "001A2B3C4D5E", "00:1a:2b:3c:4d:5e", false},
		{"r1", "mac", "00:1a:2b:3c:4d:5e", "00:1a:2b:3c:4d:5f", true},

		{"r1", "mtu", "9216", "9216", false},
		{"r1", "mtu", "0100", "100", false},
		{"r1", "mtu", "+5", "5", false},
		{"r1", "mtu", "-0", "0", false},
		{"r1", "mtu", "9216", "1500", true},
		{"r1", "mtu", "-5", "5", true},

		{"r1", "shutdown", "true", "true", false},
		{"r1", "shutdown", "true", "false", true},

		{"r1", "description", "uplink", "uplink", false},
		{"r1", "description", "uplink", "Uplink", true},
		{"r1", "description", "2001:db8::1", "2001:0db8::0001", true},
		{"r1", "hostname", "r1", "r1 ", true},

		{"c1", "speed", "100G", "100000M", true},
		{"c1", "speed", "100G", "100G", false},
		{"c1", "peer", "192.0.2.1", "192.0.2.2", true},
		{"c1", "peer", "2001:db8::1", "2001:0DB8::1", false},
	} {
		name := tc.id + "." + tc.attr + " " + tc.intended + " vs " + tc.observed
		t.Run(name, func(t *testing.T) {
			g := graph.New(reg)
			if err := g.AddNode(graph.Node{ID: "r1", Type: "router", Layer: graph.L3}, identity("hostname", "r1")); err != nil {
				t.Fatal(err)
			}
			if err := g.AddNode(graph.Node{ID: "r2", Type: "router", Layer: graph.L3}, identity("hostname", "r2")); err != nil {
				t.Fatal(err)
			}
			if err := g.AddLink(graph.Link{ID: "c1", Type: "cable", Layer: graph.Physical, A: "r1", B: "r2"}, identity("circuit-id", "c1")); err != nil {
				t.Fatal(err)
			}
			if err := g.SetAttr(graph.ID(tc.id), graph.Intended, tc.attr, tc.intended, "user:alice"); err != nil {
				t.Fatal(err)
			}
			if err := g.SetAttr(graph.ID(tc.id), graph.Observed, tc.attr, tc.observed, "collector:snmp"); err != nil {
				t.Fatal(err)
			}
			got := g.Drift()
			if !tc.drift {
				if len(got) != 0 {
					t.Fatalf("Drift() = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].ID != graph.ID(tc.id) || got[0].Name != tc.attr ||
				got[0].Intended.Value != tc.intended || got[0].Observed.Value != tc.observed {
				t.Fatalf("Drift() = %+v, want one drift of %s.%s with both values as written", got, tc.id, tc.attr)
			}
		})
	}
}
