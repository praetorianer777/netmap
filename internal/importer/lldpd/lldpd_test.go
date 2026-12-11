package lldpd_test

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/lldpd"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const source = "lldpd:web01"

func TestLldpdImporter(t *testing.T) {
	req.Verifies(t, "NETMAP-R27")

	imp, ok := importer.Default().Get("lldpd")
	if !ok {
		t.Fatal("lldpd importer is not registered")
	}
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	load := func(t *testing.T, file, src string) importer.Fragment {
		t.Helper()
		frag, err := importer.ImportFor(imp, read(t, file), src, src)
		if err != nil {
			t.Fatalf("Import(%s): %v", file, err)
		}
		return frag
	}

	t.Run("single neighbour, router and bridge", func(t *testing.T) {
		frag := load(t, "testdata/single.json", source)
		got := summarise(t, frag, source)
		want := summary{
			devices: map[string]device{
				source:       {"server", map[string]string{"hostname": source}},
				"leaf1.fra1": {"switch", map[string]string{"hostname": "leaf1.fra1", "chassis-id": "0c:29:ef:4a:00:01", "management-address": "10.0.0.11"}},
			},
			interfaces: map[string]map[string]string{
				source + "/eno1":        {"device": source, "name": "eno1"},
				"leaf1.fra1/Ethernet12": {"device": "leaf1.fra1", "name": "Ethernet12"},
			},
			links: []string{"leaf1.fra1/Ethernet12 -- " + source + "/eno1"},
		}
		got.check(t, want)
	})

	multiWant := summary{
		devices: map[string]device{
			source:       {"server", map[string]string{"hostname": source}},
			"leaf1.fra1": {"switch", map[string]string{"hostname": "leaf1.fra1", "chassis-id": "0c:29:ef:4a:00:01", "management-address": "10.0.0.11"}},
			"leaf2.fra1": {"switch", map[string]string{"hostname": "leaf2.fra1", "chassis-id": "JN11F2A3BAFC", "management-address": "10.0.0.12"}},
			"db02":       {"server", map[string]string{"hostname": "db02", "chassis-id": "3c:ec:ef:10:30:01", "management-address": "10.0.0.32"}},
			"edge1.fra1": {"router", map[string]string{"hostname": "edge1.fra1", "chassis-id": "70:10:5c:aa:bb:01", "management-address": "192.0.2.1"}},
		},
		interfaces: map[string]map[string]string{
			source + "/eno1":        {"device": source, "name": "eno1"},
			source + "/eno2":        {"device": source, "name": "eno2"},
			source + "/eno3":        {"device": source, "name": "eno3"},
			source + "/mgmt0":       {"device": source, "name": "mgmt0"},
			"leaf1.fra1/Ethernet12": {"device": "leaf1.fra1", "name": "Ethernet12"},
			"leaf2.fra1/et-0/0/12":  {"device": "leaf2.fra1", "name": "et-0/0/12"},
			"db02/eth1":             {"device": "db02", "name": "eth1", "mac-address": "3c:ec:ef:10:30:02"},
			"edge1.fra1/Gi0/0/1":    {"device": "edge1.fra1", "name": "Gi0/0/1"},
		},
		links: []string{
			"db02/eth1 -- " + source + "/eno3",
			"edge1.fra1/Gi0/0/1 -- " + source + "/mgmt0",
			"leaf1.fra1/Ethernet12 -- " + source + "/eno1",
			"leaf2.fra1/et-0/0/12 -- " + source + "/eno2",
		},
	}

	t.Run("several neighbours, list form", func(t *testing.T) {
		summarise(t, load(t, "testdata/multi.json", source), source).check(t, multiWant)
	})

	t.Run("json0 form", func(t *testing.T) {
		frag := load(t, "testdata/multi.json0", source)
		summarise(t, frag, source).check(t, multiWant)
		if !reflect.DeepEqual(frag, load(t, "testdata/multi.json", source)) {
			t.Error("json0 fragment differs from the json fragment of the same neighbours")
		}
	})

	t.Run("edge cases", func(t *testing.T) {
		cases := []struct {
			name, input string
			want        summary
		}{
			{
				name:  "no neighbours",
				input: `{"lldp": {}}`,
				want: summary{
					devices:    map[string]device{source: {"server", map[string]string{"hostname": source}}},
					interfaces: map[string]map[string]string{},
				},
			},
			{
				name: "no system name and capability off",
				input: `{"lldp": {"interface": {"eth0": {
					"chassis": {"id": {"type": "mac", "value": "02:00:00:00:00:01"}, "capability": {"type": "Bridge", "enabled": false}},
					"port": {"id": {"type": "local", "value": "7"}}}}}}`,
				want: summary{
					devices: map[string]device{
						source:              {"server", map[string]string{"hostname": source}},
						"02:00:00:00:00:01": {"server", map[string]string{"hostname": "02:00:00:00:00:01", "chassis-id": "02:00:00:00:00:01"}},
					},
					interfaces: map[string]map[string]string{
						source + "/eth0":      {"device": source, "name": "eth0"},
						"02:00:00:00:00:01/7": {"device": "02:00:00:00:00:01", "name": "7"},
					},
					links: []string{"02:00:00:00:00:01/7 -- " + source + "/eth0"},
				},
			},
			{
				name: "same neighbour reported twice",
				input: `{"lldp": {"interface": [
					{"eth0": {"chassis": {"sw9": {"id": {"type": "local", "value": "S9"}}}, "port": {"id": {"type": "ifname", "value": "ge-1"}}}},
					{"eth0": {"chassis": {"sw9": {"id": {"type": "local", "value": "S9"}}}, "port": {"id": {"type": "ifname", "value": "ge-1"}}}}]}}`,
				want: summary{
					devices: map[string]device{
						source: {"server", map[string]string{"hostname": source}},
						"sw9":  {"server", map[string]string{"hostname": "sw9", "chassis-id": "S9"}},
					},
					interfaces: map[string]map[string]string{
						source + "/eth0": {"device": source, "name": "eth0"},
						"sw9/ge-1":       {"device": "sw9", "name": "ge-1"},
					},
					links: []string{source + "/eth0 -- sw9/ge-1"},
				},
			},
		}
		for _, c := range cases {
			frag, err := importer.ImportFor(imp, []byte(c.input), source, source)
			if err != nil {
				t.Errorf("%s: Import: %v", c.name, err)
				continue
			}
			t.Run(c.name, func(t *testing.T) { summarise(t, frag, source).check(t, c.want) })
			if _, err := apply(graph.New(reg), reg, frag); err != nil {
				t.Errorf("%s: merge: %v", c.name, err)
			}
		}
	})

	t.Run("merge", func(t *testing.T) {
		g := graph.New(reg)
		for _, file := range []string{"testdata/single.json", "testdata/multi.json", "testdata/multi.json0"} {
			if _, err := apply(g, reg, load(t, file, source)); err != nil {
				t.Fatalf("merge %s: %v", file, err)
			}
		}
		if n := countLinks(g, "ethernet-link"); n != 4 {
			t.Errorf("graph holds %d ethernet-links; want 4", n)
		}
		again, err := merge.Compute(g, reg, load(t, "testdata/multi.json", source))
		if err != nil {
			t.Fatalf("Compute again: %v", err)
		}
		if !again.Empty() {
			t.Errorf("importing the same output twice plans changes: %+v", again)
		}
	})

	t.Run("one cable seen from both ends", func(t *testing.T) {
		g := graph.New(reg)
		if _, err := apply(g, reg, load(t, "testdata/single.json", "web01")); err != nil {
			t.Fatalf("merge web01: %v", err)
		}
		plan, err := apply(g, reg, load(t, "testdata/leaf1.json", "leaf1.fra1"))
		if err != nil {
			t.Fatalf("merge leaf1: %v", err)
		}
		if len(plan.Links) != 1 || plan.Links[0].New {
			t.Errorf("leaf1's link was not merged into web01's: %+v", plan.Links)
		}
		if n := countLinks(g, "ethernet-link"); n != 1 {
			t.Errorf("graph holds %d ethernet-links; want 1", n)
		}
		var ifaces int
		for _, n := range g.Nodes() {
			if n.Type == "interface" {
				ifaces++
			}
		}
		if ifaces != 2 {
			t.Errorf("graph holds %d interfaces; want 2", ifaces)
		}
	})

	t.Run("detect", func(t *testing.T) {
		for _, file := range []string{"testdata/single.json", "testdata/multi.json", "testdata/multi.json0", "testdata/leaf1.json"} {
			in := read(t, file)
			if got := imp.Detect(in); got < 0.9 {
				t.Errorf("Detect(%s) = %v; want at least 0.9", file, got)
			}
			m, err := importer.Detect(in)
			if err != nil || m.Importer.Name() != lldpd.Name {
				t.Errorf("default Detect(%s) = %+v, %v; want lldpd", file, m, err)
			}
		}
		negative := map[string]string{
			"empty":              "",
			"not json":           `{"lldp": {"interface": `,
			"netplan":            string(read(t, "../netplan/testdata/web01.yaml")),
			"no neighbours":      `{"lldp": {}}`,
			"other json":         `{"interfaces": [{"name": "lldp"}]}`,
			"lldp scalar":        `{"lldp": "interface"}`,
			"top-level list":     `[{"lldp": {"interface": {}}}]`,
			"binary":             "\x00\xff\xfe \"lldp\"",
			"interface in value": `{"lldp": {"chassis": {"interface": 1}}}`,
		}
		for name, in := range negative {
			if got := imp.Detect([]byte(in)); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		port := `"port": {"id": {"type": "ifname", "value": "ge-1"}}`
		chassis := `"chassis": {"sw9": {"id": {"type": "local", "value": "S9"}}}`
		bad := map[string]string{
			"not json":            `{"lldp": `,
			"no lldp":             `{"other": {}}`,
			"top-level list":      `[]`,
			"lldp scalar":         `{"lldp": 1}`,
			"interface scalar":    `{"lldp": {"interface": ["eth0"]}}`,
			"interface body list": `{"lldp": {"interface": {"eth0": [1]}}}`,
			"no chassis":          `{"lldp": {"interface": {"eth0": {` + port + `}}}}`,
			"no port":             `{"lldp": {"interface": {"eth0": {` + chassis + `}}}}`,
			"port without id":     `{"lldp": {"interface": {"eth0": {` + chassis + `, "port": {"descr": "x"}}}}}`,
			"no name or id":       `{"lldp": {"interface": {"eth0": {"chassis": {"id": {"type": "mac", "value": ""}}, ` + port + `}}}}`,
			"two chassis names":   `{"lldp": {"interface": {"eth0": {"chassis": {"a": {}, "b": {}}, ` + port + `}}}}`,
			"bad mgmt-ip":         `{"lldp": {"interface": {"eth0": {"chassis": {"sw9": {"mgmt-ip": "10.0.0.300"}}, ` + port + `}}}}`,
			"bad mac port":        `{"lldp": {"interface": {"eth0": {` + chassis + `, "port": {"id": {"type": "mac", "value": "nope"}}}}}}`,
			"json0 without name":  `{"lldp": [{"interface": [{` + chassis + `, ` + port + `}]}]}`,
		}
		for name, in := range bad {
			if _, err := importer.ImportFor(imp, []byte(in), source, source); !errors.Is(err, lldpd.ErrInvalid) {
				t.Errorf("Import(%s) error = %v; want ErrInvalid", name, err)
			}
		}
	})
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

func (got summary) check(t *testing.T, want summary) {
	t.Helper()
	if !reflect.DeepEqual(got.devices, want.devices) {
		t.Errorf("devices =\n%v\nwant\n%v", got.devices, want.devices)
	}
	if !reflect.DeepEqual(got.interfaces, want.interfaces) {
		t.Errorf("interfaces =\n%v\nwant\n%v", got.interfaces, want.interfaces)
	}
	if !slices.Equal(got.links, want.links) {
		t.Errorf("links =\n%q\nwant\n%q", got.links, want.links)
	}
}

// summarise reads a fragment by hostnames and interface names, checks that
// every value is observed and carries src, and that each link connects the
// interface nodes its attributes name.
func summarise(t *testing.T, f importer.Fragment, src string) summary {
	t.Helper()
	s := summary{devices: map[string]device{}, interfaces: map[string]map[string]string{}}
	check := func(id graph.ID, layer graph.Layer, as []graph.AttrValue) map[string]string {
		if layer != graph.Physical {
			t.Errorf("%q on layer %q; want physical", id, layer)
		}
		m := map[string]string{}
		for _, a := range as {
			if a.State != graph.Observed || a.Source != src {
				t.Errorf("%q attribute %q: state %q source %q; want observed from %q", id, a.Name, a.State, a.Source, src)
			}
			m[a.Name] = a.Value
		}
		return m
	}
	ifaceAt := map[graph.ID]string{}
	for _, n := range f.Nodes {
		a := check(n.Node.ID, n.Node.Layer, n.Attrs)
		if n.Node.Type == "interface" {
			key := a["device"] + "/" + a["name"]
			s.interfaces[key] = a
			ifaceAt[n.Node.ID] = key
			continue
		}
		s.devices[a["hostname"]] = device{n.Node.Type, a}
	}
	for _, l := range f.Links {
		if l.Link.Type != "ethernet-link" {
			t.Errorf("link %q has type %q; want ethernet-link", l.Link.ID, l.Link.Type)
		}
		a := check(l.Link.ID, l.Link.Layer, l.Attrs)
		end := []string{a["a-device"] + "/" + a["a-interface"], a["b-device"] + "/" + a["b-interface"]}
		if ifaceAt[l.Link.A] != end[0] || ifaceAt[l.Link.B] != end[1] {
			t.Errorf("link %q connects %q and %q; its attributes name %q", l.Link.ID, ifaceAt[l.Link.A], ifaceAt[l.Link.B], end)
		}
		s.links = append(s.links, end[0]+" -- "+end[1])
	}
	slices.Sort(s.links)
	return s
}

func apply(g *graph.Graph, reg *types.Registry, f importer.Fragment) (merge.Plan, error) {
	p, err := merge.Compute(g, reg, f)
	if err != nil {
		return merge.Plan{}, err
	}
	return p, merge.Apply(g, p)
}

func countLinks(g *graph.Graph, typ string) int {
	var n int
	for _, l := range g.Links() {
		if l.Type == typ {
			n++
		}
	}
	return n
}

func read(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
