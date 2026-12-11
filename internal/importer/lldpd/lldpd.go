// Package lldpd imports the LLDP neighbours that lldpd reports, the output
// of `lldpctl -f json` or `lldpctl -f json0`, into a fragment of observed
// values: the local host as a server with each interface that has a
// neighbour, each neighbour as a router, switch or server with the
// interface it reports, and an ethernet-link between the two interfaces.
//
// lldpctl does not name the local host in its neighbour output, so the
// importer is an importer.HostImporter: the caller supplies the local host's
// name to ImportHost, and it becomes the server's hostname and the device of
// its interfaces.
//
// The neighbour's type follows the capabilities it reports as enabled:
// Bridge makes a switch, also together with Router, because layer 3
// switches report both; Router alone makes a router; anything else, such
// as Station or no capability, makes a server. Its hostname is the system
// name, or the chassis ID when it reports no system name, and it carries
// the chassis ID and the first management address.
//
// The neighbour's interface is named by the port ID when its subtype is
// ifname. For other subtypes, such as mac or local, the port description
// names it, because Linux lldpd and many switches put the interface name
// there; without a description the raw port ID does. A port ID of subtype
// mac also becomes the interface's mac-address, or its hardware-address
// when it is not 6 bytes long (NETMAP-R125).
//
// Each link lists its two ends in a fixed order, the end with the smaller
// device and then interface name as a, so that one cable reported from
// both of its hosts yields the same identity and merges into one link.
//
// A neighbour that is the local host itself is left out, with its link and
// the local interface it was heard on: lldpd on a Proxmox host hears the
// host on every firewall bridge port of its virtual machines. A neighbour
// is the local host when its system name equals the host's name, compared
// without case and, when one of the two has no domain, by the short name
// alone; or when its chassis ID is the host's own. The host's own chassis
// IDs are those of the neighbours its name matched and, when the input
// carries the top-level "local-chassis" of `lldpctl show chassis`, the
// chassis listed there.
//
// Not imported: the chassis and port descriptions as attributes, TTL, VLAN,
// power and LLDP-MED details, and the age and protocol of the neighbour.
package lldpd

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

// Name is the name the importer registers under.
const Name = "lldpd"

// detected is the confidence Detect gives lldpctl output: high, but below
// Certain, because another JSON document could share the top-level key.
const detected importer.Confidence = 0.95

// ErrInvalid reports input that is not valid lldpctl JSON output.
var ErrInvalid = errors.New("invalid lldpctl output")

// Device types a neighbour can become.
const (
	TypeRouter = "router"
	TypeSwitch = "switch"
	TypeServer = "server"
)

// Importer reads the JSON output of lldpctl. Its zero value is ready to use.
type Importer struct{}

func init() {
	if err := importer.Register(Importer{}); err != nil {
		panic(err)
	}
}

// Name returns "lldpd".
func (Importer) Name() string { return Name }

// Detect reports high confidence for JSON whose top-level "lldp" holds an
// "interface" entry, in the json or the json0 form, and None for anything
// else.
func (Importer) Detect(input []byte) importer.Confidence {
	if !bytes.Contains(input, []byte(`"lldp"`)) {
		return importer.None
	}
	sections, _, err := parse(input)
	if err != nil {
		return importer.None
	}
	for _, s := range sections {
		if _, ok := s["interface"]; ok {
			return detected
		}
	}
	return importer.None
}

// parse returns the sections of the top-level "lldp" and the top-level
// object itself.
func parse(input []byte) ([]map[string]any, map[string]any, error) {
	var doc any
	if err := json.Unmarshal(input, &doc); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	top, ok := doc.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%w: top level is not an object", ErrInvalid)
	}
	raw, ok := top["lldp"]
	if !ok {
		return nil, nil, fmt.Errorf("%w: no top-level lldp", ErrInvalid)
	}
	var sections []map[string]any
	for _, v := range list(raw) {
		s, ok := v.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("%w: lldp is not an object", ErrInvalid)
		}
		sections = append(sections, s)
	}
	return sections, top, nil
}

// localChassis returns the chassis IDs listed under the top-level
// "local-chassis" that `lldpctl -f json show chassis` prints, in its json
// or json0 form.
func localChassis(top map[string]any) ([]string, error) {
	var ids []string
	for _, v := range list(top["local-chassis"]) {
		lc, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: local-chassis is not an object", ErrInvalid)
		}
		for _, c := range list(lc["chassis"]) {
			m, ok := c.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%w: local chassis is not an object", ErrInvalid)
			}
			_, body, err := chassis(m)
			if err != nil {
				return nil, fmt.Errorf("%w: local chassis: %w", ErrInvalid, err)
			}
			if id := text(body["id"]); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

// sameHost reports whether the system name a neighbour reports names the
// host: equal without case, or with equal short names when one of the two
// carries no domain. An IP address is compared whole.
func sameHost(name, host string) bool {
	if name == "" || host == "" {
		return false
	}
	if strings.EqualFold(name, host) {
		return true
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	ns, nd, _ := strings.Cut(name, ".")
	hs, hd, _ := strings.Cut(host, ".")
	return strings.EqualFold(ns, hs) && (nd == "" || hd == "")
}

// list reads lldpctl's habit of giving one item as itself and several as
// a list.
func list(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x
	}
	return []any{v}
}

func first(v any) (map[string]any, bool) {
	l := list(v)
	if len(l) == 0 {
		return nil, false
	}
	m, ok := l[0].(map[string]any)
	return m, ok
}

// text reads a scalar that json gives as a string and json0 as
// [{"value": ...}].
func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		return text(x["value"])
	case []any:
		if len(x) > 0 {
			return text(x[0])
		}
	}
	return ""
}

func enabled(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	switch strings.ToLower(text(v)) {
	case "true", "on", "yes", "1":
		return true
	}
	return false
}

type neighbour struct {
	local     string
	host      string
	sysName   string
	chassisID string
	mgmt      string
	typ       string
	port      string
	hwAttr    string
	mac       string
}

type builder struct {
	source string
	host   string
	frag   importer.Fragment
	device map[string]graph.ID
	iface  map[[2]string]graph.ID
	link   map[string]bool
}

func (b *builder) value(name, v string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Observed, Value: v, Source: b.source}
}

// Import turns lldpctl JSON output into a fragment whose values are all
// observed and carry source; see the package documentation for the mapping.
// Because the output does not name the local host, it returns an error
// wrapping importer.ErrHostNeeded for every valid input; use ImportHost.
func (imp Importer) Import(input []byte, source string) (importer.Fragment, error) {
	return imp.ImportHost(input, source, "")
}

// ImportHost turns lldpctl JSON output of the local host named host into a
// fragment. It returns an error wrapping ErrInvalid when input is not JSON,
// has no top-level "lldp", or holds a neighbour entry without a local
// interface name, chassis, port ID, or a system name or chassis ID, or with
// a management address or MAC port ID that does not parse, or a
// local-chassis that is not an object, and else
// importer.ErrHostNeeded when host is empty.
func (Importer) ImportHost(input []byte, source, host string) (importer.Fragment, error) {
	sections, top, err := parse(input)
	if err != nil {
		return importer.Fragment{}, err
	}
	own, err := localChassis(top)
	if err != nil {
		return importer.Fragment{}, err
	}
	var neighbours []neighbour
	for _, s := range sections {
		for _, v := range list(s["interface"]) {
			entries, err := interfaces(v)
			if err != nil {
				return importer.Fragment{}, err
			}
			for _, e := range entries {
				n, err := read(e.name, e.body)
				if err != nil {
					return importer.Fragment{}, err
				}
				neighbours = append(neighbours, n)
			}
		}
	}
	if host == "" {
		return importer.Fragment{}, importer.ErrHostNeeded
	}
	self := map[string]bool{}
	for _, id := range own {
		self[id] = true
	}
	for _, n := range neighbours {
		if n.chassisID != "" && sameHost(n.sysName, host) {
			self[n.chassisID] = true
		}
	}
	b := &builder{
		source: source,
		host:   host,
		device: map[string]graph.ID{host: "server"},
		iface:  map[[2]string]graph.ID{},
		link:   map[string]bool{},
	}
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: "server", Type: TypeServer, Layer: graph.Physical},
		Attrs: []graph.AttrValue{b.value("hostname", b.host)},
	})
	for _, n := range neighbours {
		if sameHost(n.sysName, host) || self[n.chassisID] {
			continue
		}
		b.add(n)
	}
	return b.frag, nil
}

type entry struct {
	name string
	body map[string]any
}

// interfaces reads one item of "interface": in json0 an object with
// "name", in json an object keyed by the local interface name.
func interfaces(v any) ([]entry, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: interface entry is not an object", ErrInvalid)
	}
	if _, ok := m["chassis"]; ok {
		return []entry{{text(m["name"]), m}}, nil
	}
	if _, ok := m["port"]; ok {
		return []entry{{text(m["name"]), m}}, nil
	}
	var out []entry
	for _, name := range slices.Sorted(maps.Keys(m)) {
		body, ok := m[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: interface %q is not an object", ErrInvalid, name)
		}
		out = append(out, entry{name, body})
	}
	return out, nil
}

func read(local string, e map[string]any) (neighbour, error) {
	if local == "" {
		return neighbour{}, fmt.Errorf("%w: interface entry without a name", ErrInvalid)
	}
	n := neighbour{local: local}
	c, ok := first(e["chassis"])
	if !ok {
		return neighbour{}, fmt.Errorf("%w: interface %q: no chassis", ErrInvalid, local)
	}
	host, body, err := chassis(c)
	if err != nil {
		return neighbour{}, fmt.Errorf("%w: interface %q: %w", ErrInvalid, local, err)
	}
	n.chassisID = text(body["id"])
	n.sysName = host
	n.host = cmp.Or(host, n.chassisID)
	if n.host == "" {
		return neighbour{}, fmt.Errorf("%w: interface %q: neighbour has neither system name nor chassis ID", ErrInvalid, local)
	}
	for _, ip := range list(body["mgmt-ip"]) {
		if s := text(ip); s != "" {
			a, err := netip.ParseAddr(s)
			if err != nil {
				return neighbour{}, fmt.Errorf("%w: interface %q: management address: %w", ErrInvalid, local, err)
			}
			n.mgmt = a.String()
			break
		}
	}
	caps := map[string]bool{}
	for _, v := range list(body["capability"]) {
		if m, ok := v.(map[string]any); ok && enabled(m["enabled"]) {
			caps[strings.ToLower(text(m["type"]))] = true
		}
	}
	n.typ = deviceType(caps)

	p, ok := first(e["port"])
	if !ok {
		return neighbour{}, fmt.Errorf("%w: interface %q: no port", ErrInvalid, local)
	}
	id, _ := first(p["id"])
	kind, value := text(id["type"]), text(id["value"])
	if value == "" {
		return neighbour{}, fmt.Errorf("%w: interface %q: port without ID", ErrInvalid, local)
	}
	n.port = value
	if kind != "ifname" {
		n.port = cmp.Or(text(p["descr"]), value)
	}
	if kind == "mac" {
		hw, err := net.ParseMAC(value)
		if err != nil {
			return neighbour{}, fmt.Errorf("%w: interface %q: port ID: %w", ErrInvalid, local, err)
		}
		n.hwAttr, n.mac = importer.HardwareAddressAttrFor(hw), hw.String()
	}
	return n, nil
}

// chassis returns the system name and the attributes of a chassis, which
// json keys by the system name (or, without one, does not wrap) and json0
// gives as an object with "name".
func chassis(c map[string]any) (string, map[string]any, error) {
	if id, ok := first(c["id"]); ok {
		if _, ok := id["type"]; ok {
			return text(c["name"]), c, nil
		}
	}
	if len(c) != 1 {
		return "", nil, errors.New("chassis is neither keyed by one system name nor carries an id")
	}
	for name, v := range c {
		body, ok := v.(map[string]any)
		if !ok {
			return "", nil, fmt.Errorf("chassis %q is not an object", name)
		}
		return name, body, nil
	}
	panic("unreachable")
}

func deviceType(caps map[string]bool) string {
	switch {
	case caps["bridge"]:
		return TypeSwitch
	case caps["router"]:
		return TypeRouter
	}
	return TypeServer
}

func (b *builder) add(n neighbour) {
	if _, ok := b.device[n.host]; !ok {
		id := graph.ID(fmt.Sprintf("neighbour:%q", n.host))
		b.device[n.host] = id
		attrs := []graph.AttrValue{b.value("hostname", n.host)}
		if n.chassisID != "" {
			attrs = append(attrs, b.value("chassis-id", n.chassisID))
		}
		if n.mgmt != "" {
			attrs = append(attrs, b.value("management-address", n.mgmt))
		}
		b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
			Node:  graph.Node{ID: id, Type: n.typ, Layer: graph.Physical},
			Attrs: attrs,
		})
	}
	local := b.addInterface(b.host, n.local, "", "")
	remote := b.addInterface(n.host, n.port, n.hwAttr, n.mac)

	ends := [][2]string{{b.host, n.local}, {n.host, n.port}}
	ids := []graph.ID{local, remote}
	if cmp.Or(cmp.Compare(ends[1][0], ends[0][0]), cmp.Compare(ends[1][1], ends[0][1])) < 0 {
		slices.Reverse(ends)
		slices.Reverse(ids)
	}
	key := strings.Join([]string{ends[0][0], ends[0][1], ends[1][0], ends[1][1]}, "\x00")
	if b.link[key] {
		return
	}
	b.link[key] = true
	b.frag.Links = append(b.frag.Links, importer.LinkEntry{
		Link: graph.Link{
			ID:    graph.ID(fmt.Sprintf("ethernet-link:%d", len(b.frag.Links))),
			Type:  "ethernet-link",
			Layer: graph.Physical,
			A:     ids[0],
			B:     ids[1],
		},
		Attrs: []graph.AttrValue{
			b.value("a-device", ends[0][0]),
			b.value("a-interface", ends[0][1]),
			b.value("b-device", ends[1][0]),
			b.value("b-interface", ends[1][1]),
		},
	})
}

func (b *builder) addInterface(device, name, hwAttr, hw string) graph.ID {
	key := [2]string{device, name}
	if id, ok := b.iface[key]; ok {
		return id
	}
	id := graph.ID("interface:" + name)
	if device != b.host {
		id = graph.ID(fmt.Sprintf("neighbour-interface:%q:%q", device, name))
	}
	b.iface[key] = id
	attrs := []graph.AttrValue{b.value("device", device), b.value("name", name)}
	if hw != "" {
		attrs = append(attrs, b.value(hwAttr, hw))
	}
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: id, Type: "interface", Layer: graph.Physical},
		Attrs: attrs,
	})
	return id
}

// Kind returns "neighbors": the importer reads the neighbour output of
// lldpctl only.
func (Importer) Kind([]byte) string { return "neighbors" }
