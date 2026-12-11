// Package ifupdown imports /etc/network/interfaces, the network
// configuration that ifupdown and ifupdown2 read on Debian servers and
// Proxmox VE hosts, into a fragment of intended values, the same way the
// netplan importer reads a netplan file: the host as a server, each
// interface as an interface, and each configured address as an ip-address
// that rides over its interface. Bonds ride over their members, bridges
// over their ports, VLANs over their raw device, and tunnels over the
// interface that holds their local address.
//
// An interface's kind is loopback for the loopback method, bond when it
// has bond-slaves or bond-mode or another interface names it as
// bond-master, bridge when it has bridge-ports, vlan when it has
// vlan-raw-device or is named like eth0.100 (riding over eth0), and tunnel
// for the tunnel, v4tunnel and 6to4 methods or a vxlan-id. Any other
// interface gets no kind: the file does not tell a physical port from a
// dummy or veth that a script creates, and a kind that is only a guess would
// show as drift. Option names are read with - and _ alike, as ifupdown2
// does.
//
// An interface that the file names only as a member, port or raw device is
// imported as well. Several iface stanzas of one interface, such as inet
// and inet6, add up. An alias such as eth0:1 is no interface of its own:
// its addresses belong to eth0.
//
// Addresses come from every "address" option, in CIDR form or with the
// stanza's "netmask" (dotted or a prefix length); several may share one
// line, as ifupdown2 allows. An address without a prefix length is a host
// address, /32 or /128, as `ip addr add` takes it. Every address gets the
// network and the vrf "default", because the file names neither.
//
// The file can name more configuration with "source" and
// "source-directory" lines, and "mapping" stanzas choose stanzas by a
// script. The importer reads one file and runs nothing, so it follows
// none of them; it lists each in the fragment's Notes, with its line, so
// that the user sees what the import left out.
//
// The file does not name its host, so the importer is an
// importer.HostImporter: the caller supplies the host's name to ImportHost,
// and it becomes the server's hostname and the device of its interfaces.
//
// Not imported: auto and allow-* lines, gateway, mtu, dns options, up/down
// commands and the addresses they add, bond and bridge parameters, VLAN
// IDs and bridge-vids, tunnel endpoints, vrf options, and Open vSwitch
// options.
package ifupdown

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

// Name is the name the importer registers under.
const Name = "ifupdown"

// DefaultNetwork is the network of every imported address, because the
// file does not say which isolated network its host is in.
const DefaultNetwork = "default"

// DefaultVRF is the vrf of every imported address.
const DefaultVRF = "default"

// detected is the confidence Detect gives an interfaces file: high, but
// below Certain, because the format is plain text with few markers.
const detected importer.Confidence = 0.9

// ErrInvalid reports input that is not a valid interfaces file.
var ErrInvalid = errors.New("invalid ifupdown interfaces file")

// Interface kinds, the value of the interface attribute "kind".
const (
	KindLoopback = "loopback"
	KindBond     = "bond"
	KindBridge   = "bridge"
	KindVLAN     = "vlan"
	KindTunnel   = "tunnel"
)

// Importer reads /etc/network/interfaces. Its zero value is ready to use.
type Importer struct{}

func init() {
	if err := importer.Register(Importer{}); err != nil {
		panic(err)
	}
}

// Name returns "ifupdown".
func (Importer) Name() string { return Name }

type option struct {
	line       int
	key, value string
}

type stanza struct {
	line    int
	name    string
	method  string
	options []option
}

func (s *stanza) all(key string) []option {
	var out []option
	for _, o := range s.options {
		if o.key == key {
			out = append(out, o)
		}
	}
	return out
}

func (s *stanza) get(key string) (string, bool) {
	opts := s.all(key)
	if len(opts) == 0 {
		return "", false
	}
	return opts[len(opts)-1].value, true
}

type file struct {
	stanzas []*stanza
	notes   []string
}

var vlanName = regexp.MustCompile(`^(.+)\.([0-9]+)$`)

// parse reads the stanzas of an interfaces file. Lines are joined at a
// trailing backslash, and a line whose first non-blank character is # is a
// comment.
func parse(input []byte) (file, error) {
	var f file
	var cur *stanza
	inMapping := false
	sc := bufio.NewScanner(bytes.NewReader(input))
	sc.Buffer(nil, 1<<20)
	var pending string
	pendingLine, n := 0, 0
	for sc.Scan() {
		n++
		text := strings.TrimSpace(sc.Text())
		if pending == "" {
			pendingLine = n
			if strings.HasPrefix(text, "#") {
				continue
			}
		}
		if more, ok := strings.CutSuffix(text, `\`); ok {
			pending += more + " "
			continue
		}
		line := strings.TrimSpace(pending + text)
		pending = ""
		if line == "" {
			continue
		}
		if !utf8Printable(line) {
			return file{}, fmt.Errorf("%w: line %d: not text", ErrInvalid, pendingLine)
		}
		word := strings.Fields(line)[0]
		rest := strings.TrimSpace(line[len(word):])
		switch {
		case word == "iface":
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				return file{}, fmt.Errorf("%w: line %d: iface without a name", ErrInvalid, pendingLine)
			}
			cur = &stanza{line: pendingLine, name: fields[0]}
			if len(fields) >= 3 {
				cur.method = fields[2]
			}
			f.stanzas = append(f.stanzas, cur)
			inMapping = false
		case word == "mapping":
			f.notes = append(f.notes, fmt.Sprintf("line %d: %q chooses stanzas by a script, which the import does not run", pendingLine, line))
			cur, inMapping = nil, true
		case word == "source" || word == "source-directory":
			f.notes = append(f.notes, fmt.Sprintf("line %d: %q is not followed; import the files it names on their own", pendingLine, line))
			cur, inMapping = nil, false
		case word == "auto" || strings.HasPrefix(word, "allow-") || word == "rename" ||
			word == "no-auto-down" || word == "no-scripts" || word == "template":
			cur, inMapping = nil, false
		case cur != nil:
			cur.options = append(cur.options, option{pendingLine, strings.ReplaceAll(word, "_", "-"), rest})
		case inMapping:
		default:
			return file{}, fmt.Errorf("%w: line %d: %q is outside an iface stanza", ErrInvalid, pendingLine, word)
		}
	}
	if err := sc.Err(); err != nil {
		return file{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return f, nil
}

func utf8Printable(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		return r == utf8.RuneError || (r < ' ' && r != '\t')
	})
}

// Detect reports high confidence for text that reads as an interfaces file
// with at least one iface stanza, and None for anything else.
func (Importer) Detect(input []byte) importer.Confidence {
	if !bytes.Contains(input, []byte("iface")) {
		return importer.None
	}
	f, err := parse(input)
	if err != nil || len(f.stanzas) == 0 {
		return importer.None
	}
	return detected
}

type iface struct {
	name    string
	stanzas []*stanza
	kind    string
	members []string
	rawDev  string
	local   string
	mac     string
	addrs   []netip.Prefix
	nodeID  graph.ID
}

func (i *iface) options(key string) []option {
	var out []option
	for _, s := range i.stanzas {
		out = append(out, s.all(key)...)
	}
	return out
}

func (i *iface) has(key string) bool { return len(i.options(key)) > 0 }

func (i *iface) last(key string) string {
	o := i.options(key)
	if len(o) == 0 {
		return ""
	}
	return o[len(o)-1].value
}

type builder struct {
	source string
	host   string
	frag   importer.Fragment
	ifaces map[string]*iface
	order  []string
	owner  map[netip.Addr]graph.ID
}

func (b *builder) value(name, v string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Intended, Value: v, Source: b.source}
}

func (b *builder) iface(name string) *iface {
	if i, ok := b.ifaces[name]; ok {
		return i
	}
	i := &iface{name: name, nodeID: graph.ID("interface:" + name)}
	b.ifaces[name] = i
	b.order = append(b.order, name)
	return i
}

// Import turns an interfaces file into a fragment whose values are all
// intended and carry source; see the package documentation for the
// mapping. Because the file does not name its host, it returns an error
// wrapping importer.ErrHostNeeded for every valid input; use ImportHost.
func (imp Importer) Import(input []byte, source string) (importer.Fragment, error) {
	return imp.ImportHost(input, source, "")
}

// ImportHost turns the interfaces file of the host named host into a
// fragment. It returns an error wrapping ErrInvalid when input is not text,
// holds an option outside an iface stanza, an address, netmask or
// hwaddress that does not parse, the same address twice on one interface,
// or interfaces that ride over each other, and else importer.ErrHostNeeded
// when host is empty.
func (Importer) ImportHost(input []byte, source, host string) (importer.Fragment, error) {
	f, err := parse(input)
	if err != nil {
		return importer.Fragment{}, err
	}
	b := &builder{source: source, host: host, ifaces: map[string]*iface{}, owner: map[netip.Addr]graph.ID{}}
	b.frag.Notes = f.notes
	for _, s := range f.stanzas {
		name, _, _ := strings.Cut(s.name, ":")
		i := b.iface(name)
		i.stanzas = append(i.stanzas, s)
	}
	for k := 0; k < len(b.order); k++ {
		if err := b.read(b.ifaces[b.order[k]]); err != nil {
			return importer.Fragment{}, err
		}
	}

	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: "server", Type: "server", Layer: graph.Physical},
		Attrs: []graph.AttrValue{b.value("hostname", b.host)},
	})
	for _, name := range b.order {
		b.addInterface(b.ifaces[name])
	}
	for _, name := range b.order {
		if err := b.addRides(b.ifaces[name]); err != nil {
			return importer.Fragment{}, err
		}
	}
	if host == "" {
		return importer.Fragment{}, importer.ErrHostNeeded
	}
	return b.frag, nil
}

// read works out the kind, lower interfaces, MAC address and addresses of
// i, adding the interfaces it names that have no stanza of their own.
func (b *builder) read(i *iface) error {
	for _, s := range i.stanzas {
		switch s.method {
		case "loopback":
			i.kind = cmp.Or(i.kind, KindLoopback)
		case "tunnel", "v4tunnel", "6to4":
			i.kind = cmp.Or(i.kind, KindTunnel)
		}
	}
	if master := i.last("bond-master"); master != "" && master != "none" {
		bond := b.iface(master)
		bond.kind = KindBond
		if !slices.Contains(bond.members, i.name) {
			bond.members = append(bond.members, i.name)
		}
	}
	switch {
	case i.kind == KindLoopback || i.kind == KindTunnel:
	case i.has("bond-slaves") || i.has("bond-mode") || i.kind == KindBond:
		i.kind = KindBond
		for _, m := range strings.Fields(i.last("bond-slaves")) {
			if m != "none" && !slices.Contains(i.members, m) {
				i.members = append(i.members, m)
			}
		}
	case i.has("bridge-ports"):
		i.kind = KindBridge
		for _, o := range i.options("bridge-ports") {
			pattern := false
			for _, p := range strings.Fields(o.value) {
				switch {
				case p == "none":
				case p == "noregex":
					pattern = false
				case p == "all" || p == "regex":
					b.frag.Notes = append(b.frag.Notes, fmt.Sprintf("line %d: bridge %q chooses ports by %q, which the import does not resolve", o.line, i.name, p))
					pattern = p == "regex"
				case !pattern && !slices.Contains(i.members, p):
					i.members = append(i.members, p)
				}
			}
		}
	case i.has("vlan-raw-device"):
		i.kind = KindVLAN
		i.rawDev = i.last("vlan-raw-device")
	case vlanName.MatchString(i.name):
		i.kind = KindVLAN
		i.rawDev = vlanName.FindStringSubmatch(i.name)[1]
	case i.has("vxlan-id"):
		i.kind = KindTunnel
		i.local = i.last("vxlan-local-tunnelip")
	}
	if i.kind == KindTunnel && i.local == "" {
		i.local = i.last("local")
	}
	for _, m := range i.members {
		b.iface(m)
	}
	if i.rawDev != "" {
		b.iface(i.rawDev)
	}

	if hw := i.last("hwaddress"); hw != "" {
		fields := strings.Fields(hw)
		mac := fields[len(fields)-1]
		if _, err := net.ParseMAC(mac); err != nil {
			return fmt.Errorf("%w: interface %q: hwaddress: %w", ErrInvalid, i.name, err)
		}
		i.mac = mac
	}
	for _, s := range i.stanzas {
		if err := b.readAddresses(i, s); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) readAddresses(i *iface, s *stanza) error {
	netmask, hasMask := s.get("netmask")
	for _, o := range s.all("address") {
		for _, a := range strings.Fields(o.value) {
			p, err := prefix(a, netmask, hasMask)
			if err != nil {
				return fmt.Errorf("%w: line %d: interface %q: %w", ErrInvalid, o.line, i.name, err)
			}
			if slices.ContainsFunc(i.addrs, func(q netip.Prefix) bool { return q.Addr() == p.Addr() }) {
				return fmt.Errorf("%w: line %d: interface %q: address %s given twice", ErrInvalid, o.line, i.name, p.Addr())
			}
			i.addrs = append(i.addrs, p)
		}
	}
	return nil
}

// prefix reads an address option: CIDR, or an address with the stanza's
// netmask, or a host address.
func prefix(a, netmask string, hasMask bool) (netip.Prefix, error) {
	if strings.Contains(a, "/") {
		return netip.ParsePrefix(a)
	}
	addr, err := netip.ParseAddr(a)
	if err != nil {
		return netip.Prefix{}, err
	}
	if !hasMask {
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	bits, err := strconv.Atoi(netmask)
	if err != nil {
		m, perr := netip.ParseAddr(netmask)
		if perr != nil || !m.Is4() {
			return netip.Prefix{}, fmt.Errorf("netmask %q is neither a prefix length nor a dotted mask", netmask)
		}
		mask := net.IPMask(m.AsSlice())
		ones, size := mask.Size()
		if size == 0 {
			return netip.Prefix{}, fmt.Errorf("netmask %q is not contiguous", netmask)
		}
		bits = ones
	}
	p := netip.PrefixFrom(addr, bits)
	if !p.IsValid() {
		return netip.Prefix{}, fmt.Errorf("prefix length %s does not fit address %s", netmask, addr)
	}
	return p, nil
}

func (b *builder) addInterface(i *iface) {
	attrs := []graph.AttrValue{
		b.value("device", b.host),
		b.value("name", i.name),
	}
	if i.kind != "" {
		attrs = append(attrs, b.value("kind", i.kind))
	}
	if i.mac != "" {
		attrs = append(attrs, b.value("mac-address", i.mac))
	}
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: i.nodeID, Type: "interface", Layer: graph.Physical},
		Attrs: attrs,
	})
	for _, p := range i.addrs {
		addrID := graph.ID("ip-address:" + i.name + ":" + p.Addr().String())
		b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
			Node: graph.Node{ID: addrID, Type: "ip-address", Layer: graph.L3},
			Attrs: []graph.AttrValue{
				b.value("network", DefaultNetwork),
				b.value("vrf", DefaultVRF),
				b.value("address", p.Addr().String()),
				b.value("prefix", p.Masked().String()),
			},
		})
		b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: addrID, Lower: i.nodeID})
		if _, taken := b.owner[p.Addr()]; !taken {
			b.owner[p.Addr()] = i.nodeID
		}
	}
}

func (b *builder) addRides(i *iface) error {
	lowers := slices.Clone(i.members)
	if i.rawDev != "" {
		lowers = append(lowers, i.rawDev)
	}
	for _, l := range lowers {
		lower := b.ifaces[l].nodeID
		if b.reaches(lower, i.nodeID) {
			return fmt.Errorf("%w: %q and %q ride over each other", ErrInvalid, i.name, l)
		}
		b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: i.nodeID, Lower: lower})
	}
	if i.local == "" {
		return nil
	}
	local, err := netip.ParseAddr(i.local)
	if err != nil {
		return fmt.Errorf("%w: tunnel %q: local address: %w", ErrInvalid, i.name, err)
	}
	if lower, ok := b.owner[local]; ok && !b.reaches(lower, i.nodeID) {
		b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: i.nodeID, Lower: lower})
	}
	return nil
}

// reaches reports whether from is to or rides over to in the fragment so
// far, so that no relation added closes a cycle the graph would refuse.
func (b *builder) reaches(from, to graph.ID) bool {
	seen := map[graph.ID]bool{}
	stack := []graph.ID{from}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if id == to {
			return true
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		for _, r := range b.frag.RidesOver {
			if r.Upper == id {
				stack = append(stack, r.Lower)
			}
		}
	}
	return false
}

// Kind returns "interfaces": the importer reads interfaces files only.
func (Importer) Kind([]byte) string { return "interfaces" }

// ReadsConfigFiles marks the importer as an importer.FileImporter: a host
// may have /etc/network/interfaces and files from interfaces.d.
func (Importer) ReadsConfigFiles() {}
