package lldpd_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/lldpd"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestLldpdSkipsSelfNeighbour(t *testing.T) {
	req.Verifies(t, "NETMAP-R133")

	imp, ok := importer.Default().Get("lldpd")
	if !ok {
		t.Fatal("lldpd importer is not registered")
	}
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}

	t.Run("real Proxmox captures", func(t *testing.T) {
		for host, uplinks := range map[string][]string{
			"host-02": {"host-01/description 2 -- host-02/enp8s0"},
			"host-03": {"host-01/description 24 -- host-03/nic0", "host-01/description 25 -- host-03/nic1"},
			"host-04": {"host-01/description 54 -- host-04/nic0", "host-01/description 55 -- host-04/enp41s0"},
		} {
			t.Run(host, func(t *testing.T) {
				src := host + "/lldpctl.json"
				frag, err := importer.ImportFor(imp, read(t, "../../../testdata/captures/lab1/"+src), src, host)
				if err != nil {
					t.Fatalf("Import: %v", err)
				}
				got := summarise(t, frag, src)
				if names := slices.Sorted(maps.Keys(got.devices)); !slices.Equal(names, []string{"host-01", host}) {
					t.Errorf("devices = %q; want only %s and its switch host-01", names, host)
				}
				if !slices.Equal(got.links, uplinks) {
					t.Errorf("links =\n%q\nwant\n%q", got.links, uplinks)
				}
				if _, err := apply(graph.New(reg), reg, frag); err != nil {
					t.Errorf("merge: %v", err)
				}
			})
		}
	})

	neighbour := func(local, name, chassisID, port string) string {
		return `{"` + local + `": {"chassis": {"` + name + `": {"id": {"type": "mac", "value": "` + chassisID + `"},
			"capability": {"type": "Bridge", "enabled": true}}},
			"port": {"id": {"type": "ifname", "value": "` + port + `"}}}}`
	}
	anonymous := func(local, chassisID, port string) string {
		return `{"` + local + `": {"chassis": {"id": {"type": "mac", "value": "` + chassisID + `"}},
			"port": {"id": {"type": "ifname", "value": "` + port + `"}}}}`
	}
	sw := neighbour("eth0", "sw1", "02:00:00:00:00:99", "ge-0/0/1")
	cases := []struct {
		name, host, input string
		devices           []string
	}{
		{
			name:    "fully qualified system name, short host",
			host:    "pve1",
			input:   `{"lldp": {"interface": [` + sw + `, ` + neighbour("fwpr100p0", "pve1.example.net", "02:00:00:00:00:01", "fwln100i0") + `]}}`,
			devices: []string{"pve1", "sw1"},
		},
		{
			name:    "short system name, fully qualified host",
			host:    "pve1.example.net",
			input:   `{"lldp": {"interface": [` + sw + `, ` + neighbour("fwpr100p0", "pve1", "02:00:00:00:00:01", "fwln100i0") + `]}}`,
			devices: []string{"pve1.example.net", "sw1"},
		},
		{
			name:    "same name in other case",
			host:    "pve1.example.net",
			input:   `{"lldp": {"interface": [` + sw + `, ` + neighbour("fwpr100p0", "PVE1.Example.NET", "02:00:00:00:00:01", "fwln100i0") + `]}}`,
			devices: []string{"pve1.example.net", "sw1"},
		},
		{
			name: "chassis ID learnt from the named entry",
			host: "pve1",
			input: `{"lldp": {"interface": [` + sw + `, ` + neighbour("fwpr100p0", "pve1.example.net", "02:00:00:00:00:01", "fwln100i0") +
				`, ` + anonymous("fwpr101p0", "02:00:00:00:00:01", "fwln101i0") + `]}}`,
			devices: []string{"pve1", "sw1"},
		},
		{
			name: "chassis ID from local-chassis, json",
			host: "pve1",
			input: `{"local-chassis": {"chassis": {"pve1-renamed": {"id": {"type": "mac", "value": "02:00:00:00:00:01"}}}},
				"lldp": {"interface": [` + sw + `, ` + neighbour("fwpr100p0", "old-name", "02:00:00:00:00:01", "fwln100i0") + `]}}`,
			devices: []string{"pve1", "sw1"},
		},
		{
			name: "chassis ID from local-chassis, json0",
			host: "pve1",
			input: `{"local-chassis": [{"chassis": [{"id": [{"type": "mac", "value": "02:00:00:00:00:01"}], "name": [{"value": "x"}]}]}],
				"lldp": [{"interface": [{"name": "eth0", "chassis": [{"id": [{"type": "mac", "value": "02:00:00:00:00:99"}], "name": [{"value": "sw1"}]}],
				"port": [{"id": [{"type": "ifname", "value": "ge-0/0/1"}]}]},
				{"name": "fwpr100p0", "chassis": [{"id": [{"type": "mac", "value": "02:00:00:00:00:01"}]}],
				"port": [{"id": [{"type": "ifname", "value": "fwln100i0"}]}]}]}]}`,
			devices: []string{"pve1", "sw1"},
		},
		{
			name:    "same short name in another domain is another host",
			host:    "pve1.example.net",
			input:   `{"lldp": {"interface": [` + neighbour("eth1", "pve1.example.org", "02:00:00:00:00:02", "eth1") + `]}}`,
			devices: []string{"pve1.example.net", "pve1.example.org"},
		},
		{
			name:    "longer name with the host's name as prefix",
			host:    "pve1",
			input:   `{"lldp": {"interface": [` + neighbour("eth1", "pve10.example.net", "02:00:00:00:00:02", "eth1") + `]}}`,
			devices: []string{"pve1", "pve10.example.net"},
		},
		{
			name:    "host named by address",
			host:    "10.0.0.1",
			input:   `{"lldp": {"interface": [` + neighbour("eth1", "10", "02:00:00:00:00:02", "eth1") + `]}}`,
			devices: []string{"10", "10.0.0.1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			frag, err := importer.ImportFor(imp, []byte(c.input), source, c.host)
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			got := summarise(t, frag, source)
			if names := slices.Sorted(maps.Keys(got.devices)); !slices.Equal(names, c.devices) {
				t.Errorf("devices = %q; want %q", names, c.devices)
			}
			if len(got.links) != len(c.devices)-1 {
				t.Errorf("links = %q; want one per neighbour", got.links)
			}
			for _, a := range got.interfaces {
				if strings.HasPrefix(a["name"], "fw") {
					t.Errorf("interface %s/%s heard only the host itself; want it left out", a["device"], a["name"])
				}
			}
			if _, err := apply(graph.New(reg), reg, frag); err != nil {
				t.Errorf("merge: %v", err)
			}
		})
	}

	t.Run("invalid local-chassis", func(t *testing.T) {
		for name, in := range map[string]string{
			"scalar":        `{"local-chassis": 1, "lldp": {}}`,
			"chassis list":  `{"local-chassis": {"chassis": [1]}, "lldp": {}}`,
			"two names":     `{"local-chassis": {"chassis": {"a": {}, "b": {}}}, "lldp": {}}`,
			"name not body": `{"local-chassis": {"chassis": {"a": 1}}, "lldp": {}}`,
		} {
			if _, err := importer.ImportFor(imp, []byte(in), source, source); !errors.Is(err, lldpd.ErrInvalid) {
				t.Errorf("Import(%s) error = %v; want ErrInvalid", name, err)
			}
		}
	})
}
