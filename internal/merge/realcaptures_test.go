package merge_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	_ "github.com/praetorianer777/netmap/internal/importer/bpftool"
	_ "github.com/praetorianer777/netmap/internal/importer/ifupdown"
	_ "github.com/praetorianer777/netmap/internal/importer/iproute2"
	_ "github.com/praetorianer777/netmap/internal/importer/lldpd"
	_ "github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const lab1 = "../../testdata/captures/lab1"

// lab1Waiting lists the captures in lab1 that no importer reads yet; the
// README names the importer each one waits for.
var lab1Waiting = []string{
	"host-01.snmpwalk",
	"host-02/ip-neigh.json", "host-02/ip-route.json",
	"host-03/ip-neigh.json", "host-03/ip-route.json",
	"host-04/ip-neigh.json", "host-04/ip-route.json",
	"host-05.snmpwalk", "host-06.snmpwalk", "host-07.snmpwalk",
	"host-08.snmpwalk", "host-09.snmpwalk", "host-10.snmpwalk",
	"host-11/bpftool-prog.json", "host-11/ip-neigh.json",
	"host-11/ip-route.json", "host-11/ip-route6.json",
}

// importLab1 imports every capture in lab1 that an importer recognises as
// the import endpoint does: the format is detected, the folder name is the
// host, and the fragment is staged and confirmed. It returns the captures
// no importer recognised and the importer each other capture went to.
func importLab1(t *testing.T, g *graph.Graph, reg *types.Registry) (waiting []string, used map[string]string) {
	t.Helper()
	pending := merge.NewPending(g, reg)
	used = map[string]string{}
	err := filepath.WalkDir(lab1, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "README.md" {
			return err
		}
		rel, err := filepath.Rel(lab1, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		host, _, inFolder := strings.Cut(rel, "/")
		if !inFolder {
			host = ""
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		m, err := importer.Detect(data)
		if errors.Is(err, importer.ErrUnrecognised) {
			waiting = append(waiting, rel)
			return nil
		}
		if err != nil {
			t.Errorf("%s: Detect: %v", rel, err)
			return nil
		}
		used[rel] = m.Importer.Name()
		frag, err := importer.ImportFor(m.Importer, data, rel, host)
		if err != nil {
			t.Errorf("%s: import with %s: %v", rel, m.Importer.Name(), err)
			return nil
		}
		staged, err := pending.Stage(frag, rel)
		if err != nil {
			t.Errorf("%s: Stage: %v", rel, err)
			return nil
		}
		if err := pending.Confirm(staged.ID); err != nil {
			t.Errorf("%s: Confirm: %v", rel, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return waiting, used
}

type lab1Graph struct {
	g *graph.Graph
}

func (l lab1Graph) value(id graph.ID, name string) string {
	v, _ := l.g.Attr(id, graph.Observed, name)
	return v.Value
}

func (l lab1Graph) hosts() map[string]graph.ID {
	out := map[string]graph.ID{}
	for _, n := range l.g.Nodes() {
		if n.Type == "server" {
			out[l.value(n.ID, "hostname")] = n.ID
		}
	}
	return out
}

func (l lab1Graph) iface(device, name string) (graph.ID, bool) {
	for _, n := range l.g.Nodes() {
		if n.Type == "interface" && l.value(n.ID, "device") == device && l.value(n.ID, "name") == name {
			return n.ID, true
		}
	}
	return "", false
}

func (l lab1Graph) ifaceName(id graph.ID) string {
	return l.value(id, "device") + "/" + l.value(id, "name")
}

func TestRealCapturesImport(t *testing.T) {
	req.Verifies(t, "NETMAP-R132")
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	g := graph.New(reg)
	waiting, used := importLab1(t, g, reg)
	if t.Failed() {
		t.FailNow()
	}

	t.Run("captures without importer", func(t *testing.T) {
		if !slices.Equal(waiting, lab1Waiting) {
			t.Errorf("captures no importer recognises:\n got %q\nwant %q", waiting, lab1Waiting)
		}
		for rel, name := range used {
			want := "iproute2"
			switch filepath.Base(rel) {
			case "lldpctl.json":
				want = "lldpd"
			case "bpftool-net.json":
				want = "bpftool"
			case "interfaces":
				want = "ifupdown"
			}
			if name != want {
				t.Errorf("%s went to importer %s; want %s", rel, name, want)
			}
		}
		if len(used) != 16 {
			t.Errorf("%d captures imported; want 16: %v", len(used), used)
		}
	})

	l := lab1Graph{g}
	hosts := l.hosts()
	for _, host := range []string{"host-02", "host-03", "host-04"} {
		t.Run(host, func(t *testing.T) {
			if _, ok := hosts[host]; !ok {
				t.Fatalf("no server with hostname %q; servers: %v", host, hosts)
			}
			bridge, ok := l.iface(host, "vmbr0")
			if !ok {
				t.Fatal("no interface vmbr0")
			}
			bond, ok := l.iface(host, "bond0")
			if !ok {
				t.Fatal("no interface bond0")
			}
			if !slices.Contains(g.RidesOver(bridge), bond) {
				t.Errorf("vmbr0 rides over %q; want bond0 among them", g.RidesOver(bridge))
			}
			if members := g.RidesOver(bond); len(members) != 2 {
				t.Errorf("bond0 rides over %q; want its two members", members)
			}
		})
	}

	t.Run("hosts that hear themselves appear once", func(t *testing.T) {
		for _, n := range g.Nodes() {
			name := l.value(n.ID, "hostname")
			short, _, _ := strings.Cut(name, ".")
			if id, ok := hosts[short]; ok && id != n.ID {
				t.Errorf("%s %q repeats the server %s", n.Type, name, short)
			}
		}
	})

	t.Run("lldp links hosts to switch ports", func(t *testing.T) {
		switches := map[string]bool{}
		for _, n := range g.Nodes() {
			if n.Type == "switch" {
				switches[l.value(n.ID, "hostname")] = true
			}
		}
		linked := map[string]bool{}
		for _, lk := range g.Links() {
			if lk.Type != "ethernet-link" {
				continue
			}
			for _, ends := range [][2]graph.ID{{lk.A, lk.B}, {lk.B, lk.A}} {
				local, remote := l.value(ends[0], "device"), l.value(ends[1], "device")
				if _, ok := hosts[local]; !ok || !switches[remote] {
					continue
				}
				t.Logf("%s - %s", l.ifaceName(ends[0]), l.ifaceName(ends[1]))
				bond, ok := l.iface(local, "bond0")
				if ok && slices.Contains(g.RidesOver(bond), ends[0]) {
					linked[local] = true
				}
			}
		}
		for _, host := range []string{"host-02", "host-03", "host-04"} {
			if !linked[host] {
				t.Errorf("no ethernet-link from a bond0 member of %s to a switch port", host)
			}
		}
	})
}
