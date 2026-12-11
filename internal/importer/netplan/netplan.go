// Package netplan imports netplan version 2 YAML, the network configuration
// of Ubuntu servers, into a fragment of intended values: the host as a
// server, each ethernet, bond, bridge, VLAN and tunnel as an interface, and
// each configured address as an ip-address that rides over its interface.
// Bonds and bridges ride over their member interfaces, VLANs over their
// link, and tunnels over their link or, without one, over the interface
// that holds their local address.
//
// A netplan file does not name its host, so the importer is an
// importer.HostImporter: the caller supplies the host's name to ImportHost,
// and it becomes the server's hostname and the device of its interfaces.
//
// Not imported: wifis and the other device sections, renderer, mtu, dhcp4,
// dhcp6, routes, gateway4, gateway6, nameservers, VLAN and tunnel IDs,
// tunnel mode and remote address, bond and bridge parameters, and match
// rules other than macaddress.
package netplan

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

// Name is the name the importer registers under.
const Name = "netplan"

// DefaultVRF is the vrf of every imported address, because the device
// sections give addresses without a routing table.
const DefaultVRF = "default"

// DefaultNetwork is the network of every imported address, because a
// netplan file does not say which isolated network its host is in.
const DefaultNetwork = "default"

// detected is the confidence Detect gives a netplan file: high, but below
// Certain, because another YAML format could share the shape.
const detected importer.Confidence = 0.9

// ErrInvalid reports input that is not a valid netplan version 2 file.
var ErrInvalid = errors.New("invalid netplan")

// Interface kinds, the value of the interface attribute "kind".
const (
	KindEthernet = "ethernet"
	KindBond     = "bond"
	KindBridge   = "bridge"
	KindVLAN     = "vlan"
	KindTunnel   = "tunnel"
)

// Importer reads netplan version 2 YAML. Its zero value is ready to use.
type Importer struct{}

func init() {
	if err := importer.Register(Importer{}); err != nil {
		panic(err)
	}
}

// Name returns "netplan".
func (Importer) Name() string { return Name }

type file struct {
	Network *network `yaml:"network"`
}

type network struct {
	Version   int               `yaml:"version"`
	Ethernets map[string]device `yaml:"ethernets"`
	Bonds     map[string]device `yaml:"bonds"`
	Bridges   map[string]device `yaml:"bridges"`
	VLANs     map[string]device `yaml:"vlans"`
	Tunnels   map[string]device `yaml:"tunnels"`
}

type device struct {
	Match struct {
		MACAddress string `yaml:"macaddress"`
	} `yaml:"match"`
	SetName    string    `yaml:"set-name"`
	MACAddress string    `yaml:"macaddress"`
	Addresses  []address `yaml:"addresses"`
	Interfaces []string  `yaml:"interfaces"`
	Link       string    `yaml:"link"`
	Local      string    `yaml:"local"`
}

// address is an entry of "addresses": either a plain "192.0.2.10/24" or a
// mapping from it to options such as lifetime and label.
type address string

func (a *address) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*a = address(n.Value)
		return nil
	case yaml.MappingNode:
		if len(n.Content) == 2 {
			*a = address(n.Content[0].Value)
			return nil
		}
	}
	return fmt.Errorf("line %d: address is neither a string nor a mapping with one key", n.Line)
}

func (n *network) hasDevices() bool {
	return len(n.Ethernets)+len(n.Bonds)+len(n.Bridges)+len(n.VLANs)+len(n.Tunnels) > 0
}

// Detect reports high confidence for YAML whose top-level "network" holds
// version 2 and at least one ethernets, bonds, bridges, vlans or tunnels
// entry, and None for anything else.
func (Importer) Detect(input []byte) importer.Confidence {
	if !bytes.Contains(input, []byte("network")) {
		return importer.None
	}
	var f file
	if err := yaml.Unmarshal(input, &f); err != nil || f.Network == nil {
		return importer.None
	}
	if f.Network.Version != 2 || !f.Network.hasDevices() {
		return importer.None
	}
	return detected
}

type builder struct {
	source  string
	host    string
	frag    importer.Fragment
	ifaceID map[string]graph.ID
	owner   map[netip.Addr]graph.ID
}

func (b *builder) value(name, v string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Intended, Value: v, Source: b.source}
}

// Import turns a netplan file into a fragment whose values are all
// intended and carry source; see the package documentation for the mapping.
// Because a netplan file does not name its host, it returns an error
// wrapping importer.ErrHostNeeded for every valid input; use ImportHost.
func (imp Importer) Import(input []byte, source string) (importer.Fragment, error) {
	return imp.ImportHost(input, source, "")
}

// ImportHost turns a netplan file of the host named host into a fragment.
// It returns an error wrapping ErrInvalid when input is not YAML, has no
// "network" with version 2, holds an address or MAC address that does not
// parse, or refers to an interface it does not define, and else
// importer.ErrHostNeeded when host is empty.
func (Importer) ImportHost(input []byte, source, host string) (importer.Fragment, error) {
	var f file
	if err := yaml.Unmarshal(input, &f); err != nil {
		return importer.Fragment{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if f.Network == nil {
		return importer.Fragment{}, fmt.Errorf("%w: no top-level network", ErrInvalid)
	}
	if f.Network.Version != 2 {
		return importer.Fragment{}, fmt.Errorf("%w: version %d, want 2", ErrInvalid, f.Network.Version)
	}
	b := &builder{source: source, host: host, ifaceID: map[string]graph.ID{}, owner: map[netip.Addr]graph.ID{}}
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: "server", Type: "server", Layer: graph.Physical},
		Attrs: []graph.AttrValue{b.value("hostname", b.host)},
	})

	sections := []struct {
		kind    string
		devices map[string]device
	}{
		{KindEthernet, f.Network.Ethernets},
		{KindBond, f.Network.Bonds},
		{KindBridge, f.Network.Bridges},
		{KindVLAN, f.Network.VLANs},
		{KindTunnel, f.Network.Tunnels},
	}
	for _, s := range sections {
		for _, id := range slices.Sorted(maps.Keys(s.devices)) {
			if err := b.addInterface(s.kind, id, s.devices[id]); err != nil {
				return importer.Fragment{}, err
			}
		}
	}
	for _, s := range sections {
		for _, id := range slices.Sorted(maps.Keys(s.devices)) {
			if err := b.addRides(s.kind, id, s.devices[id]); err != nil {
				return importer.Fragment{}, err
			}
		}
	}
	if host == "" {
		return importer.Fragment{}, importer.ErrHostNeeded
	}
	return b.frag, nil
}

func (b *builder) addInterface(kind, id string, d device) error {
	if _, dup := b.ifaceID[id]; dup {
		return fmt.Errorf("%w: interface %q defined twice", ErrInvalid, id)
	}
	name := id
	if d.SetName != "" {
		name = d.SetName
	}
	nodeID := graph.ID("interface:" + id)
	b.ifaceID[id] = nodeID
	attrs := []graph.AttrValue{
		b.value("device", b.host),
		b.value("name", name),
		b.value("kind", kind),
	}
	mac := d.MACAddress
	if mac == "" {
		mac = d.Match.MACAddress
	}
	if mac != "" {
		hw, err := net.ParseMAC(mac)
		if err != nil {
			return fmt.Errorf("%w: interface %q: %w", ErrInvalid, id, err)
		}
		attrs = append(attrs, b.value(importer.HardwareAddressAttrFor(hw), mac))
	}
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: nodeID, Type: "interface", Layer: graph.Physical},
		Attrs: attrs,
	})

	for _, a := range d.Addresses {
		p, err := netip.ParsePrefix(string(a))
		if err != nil {
			return fmt.Errorf("%w: interface %q: %w", ErrInvalid, id, err)
		}
		addrID := graph.ID("ip-address:" + id + ":" + p.Addr().String())
		if slices.ContainsFunc(b.frag.Nodes, func(n importer.NodeEntry) bool { return n.Node.ID == addrID }) {
			return fmt.Errorf("%w: interface %q: address %s given twice", ErrInvalid, id, p.Addr())
		}
		b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
			Node: graph.Node{ID: addrID, Type: "ip-address", Layer: graph.L3},
			Attrs: []graph.AttrValue{
				b.value("network", DefaultNetwork),
				b.value("vrf", DefaultVRF),
				b.value("address", p.Addr().String()),
				b.value("prefix", p.Masked().String()),
			},
		})
		b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: addrID, Lower: nodeID})
		if _, taken := b.owner[p.Addr()]; !taken {
			b.owner[p.Addr()] = nodeID
		}
	}
	return nil
}

func (b *builder) addRides(kind, id string, d device) error {
	upper := b.ifaceID[id]
	var lowers []string
	switch kind {
	case KindBond, KindBridge:
		lowers = d.Interfaces
	case KindVLAN:
		if d.Link == "" {
			return fmt.Errorf("%w: vlan %q has no link", ErrInvalid, id)
		}
		lowers = []string{d.Link}
	case KindTunnel:
		if d.Link != "" {
			lowers = []string{d.Link}
			break
		}
		if d.Local == "" {
			return nil
		}
		local, err := netip.ParseAddr(d.Local)
		if err != nil {
			return fmt.Errorf("%w: tunnel %q: %w", ErrInvalid, id, err)
		}
		if lower, ok := b.owner[local]; ok && !b.reaches(lower, upper) {
			b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: upper, Lower: lower})
		}
		return nil
	}
	for _, l := range lowers {
		lower, ok := b.ifaceID[l]
		if !ok {
			return fmt.Errorf("%w: %s %q refers to undefined interface %q", ErrInvalid, kind, id, l)
		}
		if b.reaches(lower, upper) {
			return fmt.Errorf("%w: %s %q and %q ride over each other", ErrInvalid, kind, id, l)
		}
		b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: upper, Lower: lower})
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

// Kind returns "config": the importer reads netplan configuration only.
func (Importer) Kind([]byte) string { return "config" }

// ReadsConfigFiles marks the importer as an importer.FileImporter: a host
// may have several netplan files.
func (Importer) ReadsConfigFiles() {}
