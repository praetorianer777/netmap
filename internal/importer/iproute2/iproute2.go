// Package iproute2 imports the JSON output of `ip -j link` and `ip -j addr`
// of a Linux host, with or without -d, into a fragment of observed values:
// the host as a server, each link as an interface with its kind, MAC
// address, administrative state ("enabled", from the UP flag) and
// operational state ("oper-state", the operstate in lower case), and each
// address as an ip-address that rides over its interface. Bond and bridge
// masters ride over their members and a link with a parent, such as a VLAN,
// rides over the parent, as in the netplan importer, so that both
// importers' fragments merge onto the same nodes.
//
// The values are observed because iproute2 reports the running state of
// the host, where netplan describes what is intended.
//
// The kind follows the netplan importer where the two correspond: bond,
// bridge and vlan stay, the tunnel drivers (vxlan, geneve, gre, ipip, sit,
// wireguard and the like) become tunnel, and a link without a driver kind
// and of link type ether is ethernet. The loopback is loopback, and any
// other driver kind, such as veth, dummy, macvlan or vrf, is taken as
// iproute2 names it. Plain `ip -j link` names no driver kinds, so there a
// link of type ether gets no kind at all: it may as well be a bond or a
// bridge, and an observed kind that is only a guess would show as drift
// against netplan.
//
// The MAC address is the permanent address when iproute2 reports one
// (permaddr, or perm_hwaddr of a bond member), because a bond member
// carries the bond's address while enslaved. An address of another length
// than 6 bytes, such as an InfiniBand or FireWire address, goes into
// hardware-address instead (NETMAP-R125). An all-zero address, such as the
// loopback's, and one that is no hardware address at all, such as a GRE
// tunnel's, are left out.
//
// Left out as well: loopback addresses (127.0.0.0/8, ::1) and link-local
// addresses (169.254.0.0/16, fe80::/10), because the same such address
// recurs on many interfaces and hosts and the ip-address identity
// (network, vrf and address) would merge them into one node; the
// rides-over of a member of a VRF device to the VRF; and mtu, qdisc,
// group, altnames, broadcast addresses, address lifetimes and the driver
// details of -d.
//
// Every address gets the network "default", because the output does not
// name one, and the vrf "default", or, on an interface enslaved to a Linux
// VRF device, the name of that device. Only output with -d tells a VRF
// device by its kind; without it the address stays in "default".
// A master or parent that the input does not list, such as a parent in
// another network namespace, gets no rides-over relation.
//
// The output does not name its host, so the importer is an
// importer.HostImporter: the caller supplies the host's name to ImportHost,
// and it becomes the server's hostname and the device of its interfaces.
package iproute2

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

// Name is the name the importer registers under.
const Name = "iproute2"

// DefaultVRF is the vrf of every imported address that is not on a member
// of a VRF device.
const DefaultVRF = "default"

// DefaultNetwork is the network of every imported address, because the
// output does not say which isolated network its host is in.
const DefaultNetwork = "default"

// detected is the confidence Detect gives iproute2 output: high, but below
// Certain, because another JSON format could share the shape.
const detected importer.Confidence = 0.9

// ErrInvalid reports input that is not valid `ip -j link` or `ip -j addr`
// output.
var ErrInvalid = errors.New("invalid iproute2 output")

// Interface kinds, the value of the interface attribute "kind", that the
// importer sets beyond the driver kinds it takes as iproute2 names them.
const (
	KindEthernet = "ethernet"
	KindLoopback = "loopback"
	KindBond     = "bond"
	KindBridge   = "bridge"
	KindVLAN     = "vlan"
	KindTunnel   = "tunnel"
)

var tunnelKinds = []string{
	"vxlan", "geneve", "bareudp", "gre", "gretap", "ip6gre", "ip6gretap",
	"erspan", "ip6erspan", "ipip", "ip6tnl", "sit", "vti", "vti6", "wireguard",
}

// Importer reads the JSON output of `ip -j link` and `ip -j addr`. Its zero
// value is ready to use.
type Importer struct{}

func init() {
	if err := importer.Register(Importer{}); err != nil {
		panic(err)
	}
}

// Name returns "iproute2".
func (Importer) Name() string { return Name }

type link struct {
	Ifname      string          `json:"ifname"`
	Link        *string         `json:"link"`
	Master      string          `json:"master"`
	Flags       []string        `json:"flags"`
	Operstate   string          `json:"operstate"`
	LinkType    string          `json:"link_type"`
	Address     string          `json:"address"`
	PermAddr    string          `json:"permaddr"`
	Promiscuity json.RawMessage `json:"promiscuity"`
	LinkInfo    *struct {
		InfoKind      string `json:"info_kind"`
		InfoSlaveData struct {
			PermHWAddr string `json:"perm_hwaddr"`
		} `json:"info_slave_data"`
	} `json:"linkinfo"`
	AddrInfo []struct {
		Family    string `json:"family"`
		Local     string `json:"local"`
		Prefixlen *int   `json:"prefixlen"`
	} `json:"addr_info"`
}

func (l *link) infoKind() string {
	if l.LinkInfo == nil {
		return ""
	}
	return l.LinkInfo.InfoKind
}

func (l *link) detailed() bool { return l.LinkInfo != nil || l.Promiscuity != nil }

func (l *link) kind() string {
	switch k := l.infoKind(); {
	case slices.Contains(tunnelKinds, k):
		return KindTunnel
	case k != "":
		return k
	case l.LinkType == "loopback":
		return KindLoopback
	case l.LinkType == "ether" && l.detailed():
		return KindEthernet
	}
	return ""
}

// hardwareAddress returns the attribute and value of the link's hardware
// address, or "" and "" when it has none worth keeping.
func (l *link) hardwareAddress() (string, string) {
	for _, s := range []string{l.PermAddr, l.permHWAddr(), l.Address} {
		hw, err := net.ParseMAC(s)
		if err == nil && slices.ContainsFunc(hw, func(b byte) bool { return b != 0 }) {
			return importer.HardwareAddressAttrFor(hw), s
		}
	}
	return "", ""
}

func (l *link) permHWAddr() string {
	if l.LinkInfo == nil {
		return ""
	}
	return l.LinkInfo.InfoSlaveData.PermHWAddr
}

// isEmpty reports whether raw is an empty JSON object, which `ip -j -4
// addr` and similar filters print for every link they filter out.
func isEmpty(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	return json.Unmarshal(raw, &m) == nil && m != nil && len(m) == 0
}

// Detect reports high confidence for a JSON array whose entries, apart
// from empty objects, are at least one and all objects with "ifname" and
// "ifindex", and None for anything else.
func (Importer) Detect(input []byte) importer.Confidence {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return importer.None
	}
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &entries); err != nil {
		return importer.None
	}
	found := false
	for _, e := range entries {
		if len(e) == 0 {
			continue
		}
		if e["ifname"] == nil || e["ifindex"] == nil {
			return importer.None
		}
		found = true
	}
	if !found {
		return importer.None
	}
	return detected
}

type builder struct {
	source  string
	host    string
	frag    importer.Fragment
	links   map[string]*link
	ifaceID map[string]graph.ID
}

func (b *builder) value(name, v string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Observed, Value: v, Source: b.source}
}

// Import turns `ip -j link` or `ip -j addr` output into a fragment whose
// values are all observed and carry source; see the package documentation
// for the mapping. Because the output does not name its host, it returns
// an error wrapping importer.ErrHostNeeded for every valid input; use
// ImportHost.
func (imp Importer) Import(input []byte, source string) (importer.Fragment, error) {
	return imp.ImportHost(input, source, "")
}

// ImportHost turns `ip -j link` or `ip -j addr` output of the host named
// host into a fragment. Empty objects in the array are skipped. It returns
// an error wrapping ErrInvalid when input is not a JSON array of objects,
// an entry has no ifname, two entries share an ifname, or an address does
// not parse or has no valid prefix length, and else importer.ErrHostNeeded
// when host is empty.
func (Importer) ImportHost(input []byte, source, host string) (importer.Fragment, error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(input, &raws); err != nil {
		return importer.Fragment{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if raws == nil {
		return importer.Fragment{}, fmt.Errorf("%w: not a JSON array", ErrInvalid)
	}
	b := &builder{source: source, host: host, links: map[string]*link{}, ifaceID: map[string]graph.ID{}}
	var order []*link
	for i, raw := range raws {
		if isEmpty(raw) {
			continue
		}
		l := &link{}
		if err := json.Unmarshal(raw, l); err != nil {
			return importer.Fragment{}, fmt.Errorf("%w: entry %d: %w", ErrInvalid, i, err)
		}
		if l.Ifname == "" {
			return importer.Fragment{}, fmt.Errorf("%w: entry %d has no ifname", ErrInvalid, i)
		}
		if _, dup := b.links[l.Ifname]; dup {
			return importer.Fragment{}, fmt.Errorf("%w: interface %q listed twice", ErrInvalid, l.Ifname)
		}
		b.links[l.Ifname] = l
		order = append(order, l)
	}

	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: "server", Type: "server", Layer: graph.Physical},
		Attrs: []graph.AttrValue{b.value("hostname", b.host)},
	})
	for _, l := range order {
		if err := b.addInterface(l); err != nil {
			return importer.Fragment{}, err
		}
	}
	for _, l := range order {
		b.addRides(l)
	}
	if host == "" {
		return importer.Fragment{}, importer.ErrHostNeeded
	}
	return b.frag, nil
}

func (b *builder) inVRF(l *link) bool {
	m, ok := b.links[l.Master]
	return ok && m.infoKind() == "vrf"
}

// vrf returns the name of the VRF device l is enslaved to, or DefaultVRF.
func (b *builder) vrf(l *link) string {
	if b.inVRF(l) {
		return l.Master
	}
	return DefaultVRF
}

func (b *builder) addInterface(l *link) error {
	nodeID := graph.ID("interface:" + l.Ifname)
	b.ifaceID[l.Ifname] = nodeID
	attrs := []graph.AttrValue{
		b.value("device", b.host),
		b.value("name", l.Ifname),
	}
	if k := l.kind(); k != "" {
		attrs = append(attrs, b.value("kind", k))
	}
	if name, hw := l.hardwareAddress(); hw != "" {
		attrs = append(attrs, b.value(name, hw))
	}
	if l.Flags != nil {
		attrs = append(attrs, b.value("enabled", fmt.Sprint(slices.Contains(l.Flags, "UP"))))
	}
	if l.Operstate != "" {
		attrs = append(attrs, b.value("oper-state", strings.ToLower(l.Operstate)))
	}
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: nodeID, Type: "interface", Layer: graph.Physical},
		Attrs: attrs,
	})

	vrf := b.vrf(l)
	for _, a := range l.AddrInfo {
		if a.Family != "inet" && a.Family != "inet6" {
			continue
		}
		addr, err := netip.ParseAddr(a.Local)
		if err != nil {
			return fmt.Errorf("%w: interface %q: %w", ErrInvalid, l.Ifname, err)
		}
		if a.Prefixlen == nil {
			return fmt.Errorf("%w: interface %q: address %s has no prefixlen", ErrInvalid, l.Ifname, addr)
		}
		p, err := addr.Prefix(*a.Prefixlen)
		if err != nil {
			return fmt.Errorf("%w: interface %q: address %s: prefix length %d", ErrInvalid, l.Ifname, addr, *a.Prefixlen)
		}
		if addr.IsLoopback() || addr.IsLinkLocalUnicast() {
			continue
		}
		addrID := graph.ID("ip-address:" + l.Ifname + ":" + addr.String())
		if slices.ContainsFunc(b.frag.Nodes, func(n importer.NodeEntry) bool { return n.Node.ID == addrID }) {
			continue
		}
		b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
			Node: graph.Node{ID: addrID, Type: "ip-address", Layer: graph.L3},
			Attrs: []graph.AttrValue{
				b.value("network", DefaultNetwork),
				b.value("vrf", vrf),
				b.value("address", addr.String()),
				b.value("prefix", p.String()),
			},
		})
		b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: addrID, Lower: nodeID})
	}
	return nil
}

func (b *builder) addRides(l *link) {
	id := b.ifaceID[l.Ifname]
	if master, ok := b.ifaceID[l.Master]; ok && !b.inVRF(l) {
		b.ride(master, id)
	}
	if l.Link != nil && l.infoKind() != "veth" {
		if parent, ok := b.ifaceID[*l.Link]; ok {
			b.ride(id, parent)
		}
	}
}

// ride adds that upper rides over lower unless it is there already or would
// close a cycle the graph refuses, as a veth pair listing each other as
// link would in plain `ip -j link`.
func (b *builder) ride(upper, lower graph.ID) {
	r := importer.RidesOver{Upper: upper, Lower: lower}
	if slices.Contains(b.frag.RidesOver, r) || b.reaches(lower, upper) {
		return
	}
	b.frag.RidesOver = append(b.frag.RidesOver, r)
}

// reaches reports whether from is to or rides over to in the fragment so
// far.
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

// Kinds of input Kind tells apart.
const (
	InputLink  = "link"
	InputAddr  = "addr"
	InputAddr4 = "addr4"
	InputAddr6 = "addr6"
)

// Kind returns InputLink for `ip -j link` output, whose entries carry no
// "addr_info", and for `ip -j addr` output InputAddr4 when its addresses are
// all IPv4, as `ip -j -4 addr` prints them, InputAddr6 when they are all
// IPv6, and InputAddr when it holds both families or none.
func (Importer) Kind(input []byte) string {
	var entries []struct {
		AddrInfo *[]struct {
			Family string `json:"family"`
		} `json:"addr_info"`
	}
	if json.Unmarshal(bytes.TrimSpace(input), &entries) != nil {
		return InputLink
	}
	addr, v4, v6 := false, false, false
	for _, e := range entries {
		if e.AddrInfo == nil {
			continue
		}
		addr = true
		for _, a := range *e.AddrInfo {
			switch a.Family {
			case "inet":
				v4 = true
			case "inet6":
				v6 = true
			}
		}
	}
	switch {
	case !addr:
		return InputLink
	case v4 && !v6:
		return InputAddr4
	case v6 && !v4:
		return InputAddr6
	}
	return InputAddr
}
