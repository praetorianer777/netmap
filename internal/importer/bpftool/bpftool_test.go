package bpftool_test

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/bpftool"
	"github.com/praetorianer777/netmap/internal/importer/iproute2"
	"github.com/praetorianer777/netmap/internal/importer/lldpd"
	"github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const source = "bpftool:web01"

func TestBpftoolImporter(t *testing.T) {
	req.Verifies(t, "NETMAP-R28")

	imp, ok := importer.Default().Get("bpftool")
	if !ok {
		t.Fatal("bpftool importer is not registered")
	}
	netInput := readFile(t, "testdata/web01-net.json")
	reloadedInput := readFile(t, "testdata/web01-net-reloaded.json")
	emptyInput := readFile(t, "testdata/empty.json")
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}

	prog := func(iface, hook, pos, mode, name, id string) map[string]string {
		m := map[string]string{"device": source, "interface": iface, "hook": hook, "position": pos}
		for k, v := range map[string]string{"mode": mode, "program-name": name, "program-id": id} {
			if v != "" {
				m[k] = v
			}
		}
		return m
	}

	t.Run("bpftool net show", func(t *testing.T) {
		frag := importFile(t, imp, netInput)
		got := summarise(t, frag)
		want := map[string]map[string]string{
			"data1/xdp/1":           prog("data1", bpftool.HookXDP, "1", "driver", "", "412"),
			"bond0/tc-ingress/1":    prog("bond0", bpftool.HookTCIngress, "1", "", "lb_ingress", "518"),
			"bond0/tc-ingress/2":    prog("bond0", bpftool.HookTCIngress, "2", "", "ratelimit.o:[classifier]", "519"),
			"bond0/tc-egress/1":     prog("bond0", bpftool.HookTCEgress, "1", "", "lb_egress", "520"),
			"vxlan42/tcx-ingress/1": prog("vxlan42", bpftool.HookTCXIngress, "1", "", "vx_policy", "601"),
		}
		if !reflect.DeepEqual(got.progs, want) {
			t.Errorf("programs =\n%v\nwant\n%v", got.progs, want)
		}
		wantOn := map[string]string{
			"data1/xdp/1":           "data1",
			"bond0/tc-ingress/1":    "bond0",
			"bond0/tc-ingress/2":    "bond0",
			"bond0/tc-egress/1":     "bond0",
			"vxlan42/tcx-ingress/1": "vxlan42",
		}
		if !reflect.DeepEqual(got.on, wantOn) {
			t.Errorf("programs ride over %v; want %v", got.on, wantOn)
		}
		wantIfaces := map[string]map[string]string{}
		for _, name := range []string{"bond0", "data1", "vxlan42"} {
			wantIfaces[name] = map[string]string{"device": source, "name": name}
		}
		if !reflect.DeepEqual(got.ifaces, wantIfaces) {
			t.Errorf("interfaces = %v; want %v", got.ifaces, wantIfaces)
		}
		if len(frag.RidesOver) != len(want) {
			t.Errorf("got %d rides-over; want one per program", len(frag.RidesOver))
		}
		if err := apply(graph.New(reg), frag); err != nil {
			t.Errorf("fragment does not fit the built-in types: %v", err)
		}
		again, err := importer.ImportFor(imp, netInput, source, source)
		if err != nil || !reflect.DeepEqual(again, frag) {
			t.Errorf("second Import differs from the first (err %v)", err)
		}
	})

	t.Run("empty output", func(t *testing.T) {
		frag := importFile(t, imp, emptyInput)
		if len(frag.Nodes) != 1 || len(frag.RidesOver) != 0 || len(frag.Links) != 0 {
			t.Errorf("fragment = %+v; want the host only", frag)
		}
	})

	t.Run("tolerated input", func(t *testing.T) {
		frag := importFile(t, imp, []byte(`[{"future":{"x":1},
			"xdp":[{"devname":"eth0","ifindex":2,"multi_attachments":[{"mode":"generic","id":10},{"mode":"driver","id":11}]},
			       {"devname":"eth1","ifindex":3,"mode":"offload","id":12,"name":"xdp_fw","extra":true}],
			"tc":[{"devname":"eth0","ifindex":2,"kind":"htb","id":20},
			      {"devname":"eth0","ifindex":2,"kind":"ingress"},
			      {"devname":"eth1","ifindex":3,"kind":"tcx/egress","name":"egress_mark","prog_id":21,"link_id":4},
			      {"devname":"eth1","ifindex":3,"kind":"tcx/egress","prog_id":22}]}]`))
		got := summarise(t, frag)
		want := map[string]map[string]string{
			"eth0/xdp/1":        prog("eth0", bpftool.HookXDP, "1", "generic", "", "10"),
			"eth0/xdp/2":        prog("eth0", bpftool.HookXDP, "2", "driver", "", "11"),
			"eth1/xdp/1":        prog("eth1", bpftool.HookXDP, "1", "offload", "xdp_fw", "12"),
			"eth0/tc-egress/1":  prog("eth0", bpftool.HookTCEgress, "1", "", "", "20"),
			"eth0/tc-ingress/1": prog("eth0", bpftool.HookTCIngress, "1", "", "", ""),
			"eth1/tcx-egress/1": prog("eth1", bpftool.HookTCXEgress, "1", "", "egress_mark", "21"),
			"eth1/tcx-egress/2": prog("eth1", bpftool.HookTCXEgress, "2", "", "", "22"),
		}
		if !reflect.DeepEqual(got.progs, want) {
			t.Errorf("programs =\n%v\nwant\n%v", got.progs, want)
		}
		if err := apply(graph.New(reg), frag); err != nil {
			t.Errorf("fragment does not fit the built-in types: %v", err)
		}

		frag = importFile(t, imp, []byte(`[{"tc":[{"devname":"eth0","kind":"clsact/ingress","id":5}]}]`))
		if got := summarise(t, frag); len(got.progs) != 1 {
			t.Errorf("tc without xdp section gave %v; want one program", got.progs)
		}
	})

	t.Run("detect", func(t *testing.T) {
		for name, in := range map[string][]byte{"net": netInput, "reloaded": reloadedInput, "empty": emptyInput} {
			if got := imp.Detect(in); got < 0.5 {
				t.Errorf("Detect(%s) = %v; want high confidence", name, got)
			}
			m, err := importer.Detect(in)
			if err != nil || m.Importer.Name() != bpftool.Name {
				t.Errorf("importer.Detect(%s) = %v, %v; want bpftool", name, m.Importer, err)
			}
		}

		others := map[string]struct {
			file, importer string
		}{
			"ip -j -d addr": {"../iproute2/testdata/web01-addr.json", iproute2.Name},
			"ip -j link":    {"../iproute2/testdata/web01-link.json", iproute2.Name},
			"lldpctl json":  {"../lldpd/testdata/leaf1.json", lldpd.Name},
			"netplan":       {"../netplan/testdata/web01.yaml", netplan.Name},
		}
		for name, o := range others {
			in := readFile(t, o.file)
			if got := imp.Detect(in); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
			if m, err := importer.Detect(in); err != nil || m.Importer.Name() != o.importer {
				t.Errorf("importer.Detect(%s) = %v, %v; want %s", name, m.Importer, err, o.importer)
			}
		}
		for _, other := range []importer.Importer{iproute2.Importer{}, lldpd.Importer{}, netplan.Importer{}} {
			if got := other.Detect(netInput); got != importer.None {
				t.Errorf("%s Detect(bpftool net) = %v; want None", other.Name(), got)
			}
		}

		negative := map[string]string{
			"empty":            "",
			"empty array":      "[]",
			"empty object":     "[{}]",
			"object":           `{"xdp":[],"tc":[]}`,
			"not json":         `[{"xdp":[`,
			"other keys first": `[{"flow_dissector":[]},{"xdp":[]}]`,
			"iproute2 link":    `[{"ifindex":2,"ifname":"eth0"}]`,
			"array of strings": `["xdp"]`,
			"yaml list":        "- xdp: []\n",
			"binary":           "\x00\xff[",
		}
		for name, in := range negative {
			if got := imp.Detect([]byte(in)); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
		}
		positive := map[string]string{
			"xdp only": `[{"xdp":[]}]`,
			"tc only":  ` [{"tc":[{"devname":"eth0","kind":"clsact/egress","id":3}]}] `,
		}
		for name, in := range positive {
			if got := imp.Detect([]byte(in)); got < 0.5 {
				t.Errorf("Detect(%s) = %v; want high confidence", name, got)
			}
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		bad := map[string]string{
			"empty":          "",
			"not json":       `[{"xdp":[`,
			"object":         `{"xdp":[],"tc":[]}`,
			"null":           `null`,
			"null entry":     `[null]`,
			"string entry":   `["xdp"]`,
			"xdp not array":  `[{"xdp":{"devname":"eth0"}}]`,
			"xdp null entry": `[{"xdp":[null]}]`,
			"xdp no devname": `[{"xdp":[{"ifindex":2,"mode":"driver","id":4}]}]`,
			"tc no devname":  `[{"tc":[{"ifindex":2,"kind":"clsact/ingress","id":4}]}]`,
			"tc no kind":     `[{"tc":[{"devname":"eth0","id":4}]}]`,
			"tc bad kind":    `[{"tc":[{"devname":"eth0","kind":"clsact/sideways","id":4}]}]`,
			"wrong type":     `[{"tc":[{"devname":7,"kind":"clsact/ingress"}]}]`,
			"negative id":    `[{"xdp":[{"devname":"eth0","mode":"driver","id":-1}]}]`,
		}
		for name, in := range bad {
			if _, err := importer.ImportFor(imp, []byte(in), source, source); !errors.Is(err, bpftool.ErrInvalid) {
				t.Errorf("Import(%s) error = %v; want ErrInvalid", name, err)
			}
		}
	})

	t.Run("merges with iproute2", func(t *testing.T) {
		const host = "web01"
		g := graph.New(reg)
		links, err := iproute2.Importer{}.ImportHost(readFile(t, "../iproute2/testdata/web01-addr.json"), host, host)
		if err != nil {
			t.Fatalf("iproute2 Import: %v", err)
		}
		mergeInto(t, g, reg, links)
		progs, err := importer.ImportFor(imp, netInput, host, host)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		plan := mergeInto(t, g, reg, progs)

		var matched []string
		for _, c := range plan.Nodes {
			switch {
			case c.Node.Type == "ebpf-program" && !c.New:
				t.Errorf("program %q matched an existing node", c.Node.ID)
			case c.Node.Type != "ebpf-program" && c.New:
				t.Errorf("%s %q added; want it merged onto iproute2's", c.Node.Type, c.Node.ID)
			case c.Node.Type == "interface":
				name, _ := g.Attr(c.Node.ID, graph.Observed, "name")
				matched = append(matched, name.Value)
			}
		}
		slices.Sort(matched)
		if want := []string{"bond0", "data1", "vxlan42"}; !reflect.DeepEqual(matched, want) {
			t.Errorf("interfaces merged onto iproute2's: %v; want %v", matched, want)
		}

		count := map[string]int{}
		for _, n := range g.Nodes() {
			count[n.Type]++
		}
		if want := map[string]int{"server": 1, "interface": 9, "ip-address": 5, "ebpf-program": 5}; !reflect.DeepEqual(count, want) {
			t.Errorf("graph holds %v; want %v", count, want)
		}
		for _, n := range g.Nodes() {
			if n.Type != "ebpf-program" {
				continue
			}
			iface, _ := g.Attr(n.ID, graph.Observed, "interface")
			lower := g.RidesOver(n.ID)
			if len(lower) != 1 {
				t.Errorf("%q rides over %v; want its interface", n.ID, lower)
				continue
			}
			name, _ := g.Attr(lower[0], graph.Observed, "name")
			if name.Value != iface.Value {
				t.Errorf("%q on interface %q rides over %q", n.ID, iface.Value, name.Value)
			}
		}
	})
}

func TestReloadedEBPFProgramUpdatesExistingNode(t *testing.T) {
	req.Verifies(t, "NETMAP-R87")

	imp, ok := importer.Default().Get("bpftool")
	if !ok {
		t.Fatal("bpftool importer is not registered")
	}
	netInput := readFile(t, "testdata/web01-net.json")
	reloadedInput := readFile(t, "testdata/web01-net-reloaded.json")
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}

	t.Run("same programs reloaded", func(t *testing.T) {
		g := graph.New(reg)
		first, err := importer.ImportFor(imp, netInput, source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		mergeInto(t, g, reg, first)
		before := len(g.Nodes())
		reloaded, err := importer.ImportFor(imp, reloadedInput, source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		plan := mergeInto(t, g, reg, reloaded)
		if len(g.Nodes()) != before {
			t.Errorf("graph has %d nodes after reload; want %d", len(g.Nodes()), before)
		}
		changed := map[string]string{}
		for _, c := range plan.Nodes {
			if c.New {
				t.Errorf("reload adds node %q", c.Node.ID)
			}
			for _, a := range c.Attrs {
				if c.Node.Type != "ebpf-program" || a.Name != "program-id" {
					t.Errorf("reload changes %s of %q to %q; want only program-id", a.Name, c.Node.ID, a.Value)
					continue
				}
				changed[string(c.Node.ID)] = a.Value
			}
		}
		wantIDs := []string{"1033", "1040", "1041", "1042", "1050"}
		var gotIDs []string
		for _, n := range g.Nodes() {
			if v, ok := g.Attr(n.ID, graph.Observed, "program-id"); ok {
				gotIDs = append(gotIDs, v.Value)
			}
		}
		slices.Sort(gotIDs)
		if !reflect.DeepEqual(gotIDs, wantIDs) || len(changed) != len(wantIDs) {
			t.Errorf("program IDs after reload = %v (changed %v); want %v", gotIDs, changed, wantIDs)
		}
		if len(plan.RidesOver) != 0 {
			t.Errorf("reload adds rides-over %v; want none", plan.RidesOver)
		}
	})

	t.Run("program replaced by another", func(t *testing.T) {
		g := graph.New(reg)
		first, err := importer.ImportFor(imp, netInput, source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		mergeInto(t, g, reg, first)
		before := g.Nodes()
		var egress graph.ID
		for _, n := range before {
			if hook, ok := g.Attr(n.ID, graph.Observed, "hook"); ok && hook.Value == bpftool.HookTCEgress {
				egress = n.ID
			}
		}
		if egress == "" {
			t.Fatal("no tc-egress program after the first import")
		}

		replaced := bytes.Replace(netInput, []byte(`"name": "lb_egress:[520]",
                "id": 520`), []byte(`"name": "shaper:[2001]",
                "id": 2001`), 1)
		if bytes.Equal(replaced, netInput) {
			t.Fatal("test input does not contain the lb_egress program")
		}
		second, err := importer.ImportFor(imp, replaced, source, source)
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		plan := mergeInto(t, g, reg, second)
		for _, c := range plan.Nodes {
			if c.New {
				t.Errorf("replacement adds node %q", c.Node.ID)
			}
		}
		if after := g.Nodes(); !reflect.DeepEqual(after, before) {
			t.Errorf("nodes after replacement = %v; want %v", after, before)
		}
		for name, want := range map[string]string{"program-id": "2001", "program-name": "shaper", "interface": "bond0", "position": "1"} {
			if v, _ := g.Attr(egress, graph.Observed, name); v.Value != want {
				t.Errorf("%s of %q = %q; want %q", name, egress, v.Value, want)
			}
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
	progs  map[string]map[string]string
	on     map[string]string
}

func summarise(t *testing.T, f importer.Fragment) summary {
	t.Helper()
	s := summary{ifaces: map[string]map[string]string{}, progs: map[string]map[string]string{}, on: map[string]string{}}
	nameOf := map[graph.ID]string{}
	for _, n := range nodesOfType(f, "interface") {
		a := attrs(n)
		s.ifaces[a["name"]] = a
		nameOf[n.Node.ID] = a["name"]
	}
	for _, n := range nodesOfType(f, "ebpf-program") {
		if n.Node.Layer != graph.L2 {
			t.Errorf("program node %q on layer %q; want l2", n.Node.ID, n.Node.Layer)
		}
		a := attrs(n)
		key := a["interface"] + "/" + a["hook"] + "/" + a["position"]
		s.progs[key] = a
		for _, r := range f.RidesOver {
			if r.Upper == n.Node.ID {
				s.on[key] = nameOf[r.Lower]
			}
		}
	}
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
