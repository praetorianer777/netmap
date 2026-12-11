package ifupdown_test

import (
	"cmp"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/ifupdown"
	_ "github.com/praetorianer777/netmap/internal/importer/iproute2"
	_ "github.com/praetorianer777/netmap/internal/importer/lldpd"
	_ "github.com/praetorianer777/netmap/internal/importer/netplan"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const lab1 = "../../../testdata/captures/lab1/"

func TestIfupdownImporter(t *testing.T) {
	req.Verifies(t, "NETMAP-R131")

	imp, ok := importer.Default().Get("ifupdown")
	if !ok {
		t.Fatal("ifupdown importer is not registered")
	}
	reg, err := types.Builtin()
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}

	t.Run("real Proxmox hosts", func(t *testing.T) {
		for host, want := range map[string]struct {
			members []string
			plain   []string
			addr    string
		}{
			"host-02": {[]string{"enp7s0", "enp8s0"}, []string{"enp7s0", "enp8s0"}, "10.168.92.30"},
			"host-03": {[]string{"nic0", "nic1"}, []string{"nic0", "nic1", "nic2", "nic3"}, "10.168.92.31"},
			"host-04": {[]string{"enp41s0", "nic0"}, []string{"enp41s0", "nic0"}, "10.168.92.32"},
		} {
			t.Run(host, func(t *testing.T) {
				src := host + "/interfaces"
				input := read(t, lab1+src)
				m, err := importer.Detect(input)
				if err != nil || m.Importer.Name() != ifupdown.Name {
					t.Fatalf("Detect = %v, %v; want ifupdown", m.Importer, err)
				}
				frag := load(t, imp, input, src, host)
				got := summarise(t, frag, src, host)
				wantIfaces := map[string]string{"lo": "loopback", "bond0": "bond", "vmbr0": "bridge"}
				for _, p := range want.plain {
					wantIfaces[p] = ""
				}
				if !reflect.DeepEqual(got.kinds, wantIfaces) {
					t.Errorf("interfaces and kinds = %v; want %v", got.kinds, wantIfaces)
				}
				var rides []string
				for _, m := range want.members {
					rides = append(rides, "bond0 > "+m)
				}
				rides = append(rides, "vmbr0 > bond0")
				if !slices.Equal(got.rides, rides) {
					t.Errorf("rides-over = %q; want %q", got.rides, rides)
				}
				wantAddrs := map[string]string{want.addr: "vmbr0 network default vrf default prefix 10.168.92.0/24"}
				if !reflect.DeepEqual(got.addrs, wantAddrs) {
					t.Errorf("addresses = %v; want %v", got.addrs, wantAddrs)
				}
				if len(frag.Notes) != 0 {
					t.Errorf("notes = %q; want none", frag.Notes)
				}

				g := graph.New(reg)
				mergeInto(t, g, reg, frag)
				liveInput := read(t, lab1+host+"/ip-addr.json")
				mergeInto(t, g, reg, load(t, mustDetect(t, liveInput), liveInput, host+"/ip-addr.json", host))
				both := func(typ, key, value string) {
					var found int
					for _, n := range g.Nodes() {
						intended, _ := g.Attr(n.ID, graph.Intended, key)
						observed, _ := g.Attr(n.ID, graph.Observed, key)
						if n.Type == typ && (intended.Value == value || observed.Value == value) {
							found++
							if intended.Value != value || observed.Value != value {
								t.Errorf("%s %s: intended %q, observed %q; want both", typ, value, intended.Value, observed.Value)
							}
						}
					}
					if found != 1 {
						t.Errorf("%d %s nodes with %s %s; want the configured and the live one merged", found, typ, key, value)
					}
				}
				for _, name := range append([]string{"bond0", "vmbr0"}, want.members...) {
					both("interface", "name", name)
				}
				both("ip-address", "address", want.addr)
			})
		}
	})

	t.Run("stanzas and options", func(t *testing.T) {
		input := `# a comment
auto lo
iface lo inet loopback

allow-hotplug eno1
iface eno1 inet static
    address 192.0.2.10
    netmask	255.255.255.0
    hwaddress ether 3c:ec:ef:10:20:01
iface eno1 inet6 static
    address 2001:db8::10
    netmask 64
iface eno1:1 inet static
    address 192.0.2.11/24

iface eno2 inet manual
    bond-master bond0
iface eno3 inet manual
    bond_master bond0
iface bond0 inet manual
    bond-slaves none
    bond-mode 802.3ad

iface br0 inet static
    bridge_ports bond0 \
        eno4
    address 198.51.100.1/24 198.51.100.2/24
    gateway 198.51.100.254

iface br1 inet manual
    bridge-ports none

iface br0.100 inet static
    address 203.0.113.1/24
iface vlan200 inet manual
    vlan-raw-device bond0

iface gre1 inet tunnel
    mode gre
    local 192.0.2.10
    endpoint 192.0.2.99
    address 10.9.9.1/30

iface vx42 inet manual
    vxlan-id 42
    vxlan-local-tunnelip 198.51.100.1

iface host1 inet static
    address 192.0.2.50
`
		frag := load(t, imp, []byte(input), source, source)
		got := summarise(t, frag, source, source)
		wantKinds := map[string]string{
			"lo": "loopback", "eno1": "", "eno2": "", "eno3": "", "eno4": "", "bond0": "bond",
			"br0": "bridge", "br1": "bridge", "br0.100": "vlan", "vlan200": "vlan",
			"gre1": "tunnel", "vx42": "tunnel", "host1": "",
		}
		if !reflect.DeepEqual(got.kinds, wantKinds) {
			t.Errorf("interfaces and kinds = %v; want %v", got.kinds, wantKinds)
		}
		wantRides := []string{
			"bond0 > eno2", "bond0 > eno3", "br0 > bond0", "br0 > eno4",
			"br0.100 > br0", "gre1 > eno1", "vlan200 > bond0", "vx42 > br0",
		}
		if !slices.Equal(got.rides, wantRides) {
			t.Errorf("rides-over = %q; want %q", got.rides, wantRides)
		}
		wantAddrs := map[string]string{
			"192.0.2.10":   "eno1 network default vrf default prefix 192.0.2.0/24",
			"2001:db8::10": "eno1 network default vrf default prefix 2001:db8::/64",
			"192.0.2.11":   "eno1 network default vrf default prefix 192.0.2.0/24",
			"198.51.100.1": "br0 network default vrf default prefix 198.51.100.0/24",
			"198.51.100.2": "br0 network default vrf default prefix 198.51.100.0/24",
			"203.0.113.1":  "br0.100 network default vrf default prefix 203.0.113.0/24",
			"10.9.9.1":     "gre1 network default vrf default prefix 10.9.9.0/30",
			"192.0.2.50":   "host1 network default vrf default prefix 192.0.2.50/32",
		}
		if !reflect.DeepEqual(got.addrs, wantAddrs) {
			t.Errorf("addresses = %v; want %v", got.addrs, wantAddrs)
		}
		if got.macs["eno1"] != "3c:ec:ef:10:20:01" {
			t.Errorf("eno1 mac-address = %q; want 3c:ec:ef:10:20:01", got.macs["eno1"])
		}
		if _, err := merge.Compute(graph.New(reg), reg, frag); err != nil {
			t.Errorf("fragment does not fit the built-in types: %v", err)
		}
		again := load(t, imp, []byte(input), source, source)
		if !reflect.DeepEqual(again, frag) {
			t.Error("second import differs from the first")
		}
	})

	t.Run("lines it cannot follow are reported", func(t *testing.T) {
		input := `source /etc/network/interfaces.d/*
source-directory interfaces.d

auto eth0
iface eth0 inet dhcp

mapping eth1
    script /usr/local/sbin/map-scheme
    map HOME eth1-home

iface br9 inet manual
    bridge-ports regex eth.* noregex eth7
`
		frag := load(t, imp, []byte(input), source, source)
		want := []string{
			`line 1: "source /etc/network/interfaces.d/*" is not followed; import the files it names on their own`,
			`line 2: "source-directory interfaces.d" is not followed; import the files it names on their own`,
			`line 7: "mapping eth1" chooses stanzas by a script, which the import does not run`,
			`line 12: bridge "br9" chooses ports by "regex", which the import does not resolve`,
		}
		if !slices.Equal(frag.Notes, want) {
			t.Errorf("notes =\n%q\nwant\n%q", frag.Notes, want)
		}
		got := summarise(t, frag, source, source)
		if want := map[string]string{"eth0": "", "br9": "bridge", "eth7": ""}; !reflect.DeepEqual(got.kinds, want) {
			t.Errorf("interfaces = %v; want %v", got.kinds, want)
		}

		staged, err := merge.NewPending(graph.New(reg), reg).Stage(frag, source)
		if err != nil {
			t.Fatalf("Stage: %v", err)
		}
		if !slices.Equal(staged.Notes, want) {
			t.Errorf("staged notes = %q; want the fragment's", staged.Notes)
		}
	})

	t.Run("detect", func(t *testing.T) {
		if got := imp.Detect([]byte("auto lo\niface lo inet loopback\n")); got < 0.5 {
			t.Errorf("Detect(minimal file) = %v; want high confidence", got)
		}
		negative := map[string]string{
			"empty":       "",
			"only source": "source /etc/network/interfaces.d/*\n",
			"prose":       "the iface eth0 is down\n",
			"netplan":     string(read(t, "../netplan/testdata/web01.yaml")),
			"ip -j addr":  string(read(t, lab1+"host-02/ip-addr.json")),
			"lldpctl":     string(read(t, lab1+"host-02/lldpctl.json")),
			"binary":      "iface \x00\x01\xff",
		}
		for name, in := range negative {
			if got := imp.Detect([]byte(in)); got != importer.None {
				t.Errorf("Detect(%s) = %v; want None", name, got)
			}
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		bad := map[string]string{
			"option before stanza":  "address 192.0.2.1/24\n",
			"iface without name":    "iface\n",
			"bad address":           "iface eth0 inet static\n address 192.0.2.300/24\n",
			"bad netmask":           "iface eth0 inet static\n address 192.0.2.1\n netmask 255.0.255.0\n",
			"netmask too long":      "iface eth0 inet static\n address 192.0.2.1\n netmask 33\n",
			"netmask word":          "iface eth0 inet static\n address 192.0.2.1\n netmask wide\n",
			"bad hwaddress":         "iface eth0 inet manual\n hwaddress ether nope\n",
			"address twice":         "iface eth0 inet static\n address 192.0.2.1/24\niface eth0 inet static\n address 192.0.2.1/24\n",
			"bonds over each other": "iface bond0 inet manual\n bond-slaves bond1\niface bond1 inet manual\n bond-slaves bond0\n",
			"bad tunnel local":      "iface gre1 inet tunnel\n local nowhere\n",
		}
		for name, in := range bad {
			if _, err := importer.ImportFor(imp, []byte(in), source, source); !errors.Is(err, ifupdown.ErrInvalid) {
				t.Errorf("Import(%s) error = %v; want ErrInvalid", name, err)
			}
		}
		if _, err := imp.Import([]byte("iface eth0 inet dhcp\n"), source); !errors.Is(err, importer.ErrHostNeeded) {
			t.Errorf("Import without host error = %v; want ErrHostNeeded", err)
		}
	})
}

const source = "ifupdown:web01"

func load(t *testing.T, imp importer.Importer, input []byte, src, host string) importer.Fragment {
	t.Helper()
	frag, err := importer.ImportFor(imp, input, src, host)
	if err != nil {
		t.Fatalf("import %s: %v", src, err)
	}
	return frag
}

func mustDetect(t *testing.T, input []byte) importer.Importer {
	t.Helper()
	m, err := importer.Detect(input)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	return m.Importer
}

type summary struct {
	kinds map[string]string
	macs  map[string]string
	addrs map[string]string
	rides []string
}

// summarise reads a fragment by interface names, checks that every value
// is intended and carries src, and that the server and every interface
// name host.
func summarise(t *testing.T, f importer.Fragment, src, host string) summary {
	t.Helper()
	s := summary{kinds: map[string]string{}, macs: map[string]string{}, addrs: map[string]string{}}
	name := map[graph.ID]string{}
	var servers int
	for _, n := range f.Nodes {
		a := map[string]string{}
		for _, v := range n.Attrs {
			if v.State != graph.Intended || v.Source != src {
				t.Errorf("%q attribute %q: state %q source %q; want intended from %q", n.Node.ID, v.Name, v.State, v.Source, src)
			}
			a[v.Name] = v.Value
		}
		switch n.Node.Type {
		case "server":
			servers++
			if a["hostname"] != host {
				t.Errorf("server hostname %q; want %q", a["hostname"], host)
			}
		case "interface":
			if a["device"] != host {
				t.Errorf("interface %q on device %q; want %q", a["name"], a["device"], host)
			}
			s.kinds[a["name"]] = a["kind"]
			if a["mac-address"] != "" {
				s.macs[a["name"]] = a["mac-address"]
			}
			name[n.Node.ID] = a["name"]
		case "ip-address":
			name[n.Node.ID] = a["address"]
			s.addrs[a["address"]] = "network " + a["network"] + " vrf " + a["vrf"] + " prefix " + a["prefix"]
		}
	}
	if servers != 1 {
		t.Errorf("%d servers; want 1", servers)
	}
	for _, r := range f.RidesOver {
		if _, isAddr := s.addrs[name[r.Upper]]; isAddr {
			s.addrs[name[r.Upper]] = name[r.Lower] + " " + s.addrs[name[r.Upper]]
			continue
		}
		s.rides = append(s.rides, name[r.Upper]+" > "+name[r.Lower])
	}
	slices.SortFunc(s.rides, cmp.Compare)
	return s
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

func read(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
