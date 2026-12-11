// Package snmplldp discovers a network over SNMP: starting from seed
// addresses it reads each device's LLDP-MIB neighbour table, follows the
// neighbours' management addresses breadth first up to a hop limit, and
// returns the devices, their interfaces and the links between them as an
// importer.Fragment of observed values.
//
// The fragment looks like an lldpd import of the same network, so the merge
// engine treats both alike: each device is a router, switch or server with
// hostname, chassis-id and management-address; each interface that carries
// a link is an interface node identified by device and name; each link is an
// ethernet-link whose two ends are ordered by device and then interface
// name, so a cable seen from both of its devices yields one link.
//
// Devices are told apart by their LLDP chassis ID. A device's hostname is the
// sysName it reports when it is polled, else the system name its neighbours
// report, else its chassis ID. Its type follows its enabled capabilities with
// the rule the lldpd importer uses (NETMAP-R85): bridge makes a switch,
// router alone a router, anything else a server. A polled device's own
// lldpLocSysCapEnabled wins over what its neighbours report.
//
// Interfaces are named as the lldpd importer names them: by the port ID when
// its subtype is interfaceName, otherwise by the port description, otherwise
// by the port ID itself. A port ID of subtype macAddress also becomes the
// interface's mac-address, or its hardware-address when it is not 6 bytes
// long (NETMAP-R125).
//
// Only LLDP-MIB (1.0.8802.1.1.2) is read; LLDP-V2-MIB is not.
package snmplldp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/praetorianer777/netmap/internal/discovery"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

// DefaultSource is the attribute source a discovery uses when Config.Source
// is empty.
const DefaultSource = "discovery:snmp-lldp"

// Defaults applied to a zero Config field.
const (
	DefaultPort    = 161
	DefaultTimeout = 2 * time.Second
)

// ErrConfig reports a Config that cannot start a discovery.
var ErrConfig = errors.New("invalid SNMP LLDP discovery configuration")

// Version is the SNMP version a discovery speaks.
type Version string

// Supported SNMP versions.
const (
	V2c Version = "v2c"
	V3  Version = "v3"
)

// AuthProtocol is the SNMPv3 USM authentication protocol; empty means none.
type AuthProtocol string

// Supported authentication protocols.
const (
	NoAuth AuthProtocol = ""
	MD5    AuthProtocol = "MD5"
	SHA    AuthProtocol = "SHA"
	SHA224 AuthProtocol = "SHA224"
	SHA256 AuthProtocol = "SHA256"
	SHA384 AuthProtocol = "SHA384"
	SHA512 AuthProtocol = "SHA512"
)

// PrivProtocol is the SNMPv3 USM privacy protocol; empty means none.
type PrivProtocol string

// Supported privacy protocols. AES192C and AES256C are the Cisco variants of
// key extension.
const (
	NoPriv  PrivProtocol = ""
	DES     PrivProtocol = "DES"
	AES     PrivProtocol = "AES"
	AES192  PrivProtocol = "AES192"
	AES256  PrivProtocol = "AES256"
	AES192C PrivProtocol = "AES192C"
	AES256C PrivProtocol = "AES256C"
)

// USM holds the credentials of an SNMPv3 user.
type USM struct {
	User           string
	AuthProtocol   AuthProtocol
	AuthPassphrase string
	PrivProtocol   PrivProtocol
	PrivPassphrase string
}

// Config describes one discovery.
type Config struct {
	// Seeds are the addresses, IP addresses or host names, the walk starts
	// from. At least one is required.
	Seeds []string
	// Port is the UDP port of every agent; 0 means DefaultPort.
	Port uint16
	// Version selects Community (V2c) or USM (V3).
	Version   Version
	Community string
	USM       USM
	// Timeout is the wait for one answer; 0 means DefaultTimeout. Retries
	// is how often a request is resent after a timeout.
	Timeout time.Duration
	Retries int
	// HopLimit is how many LLDP hops away from a seed devices are polled:
	// 0 polls only the seeds, whose neighbours still appear in the result.
	HopLimit int
	// MaxDevices stops the walk after that many devices answered; 0 means
	// no limit.
	MaxDevices int
	// Source goes into the Source of every attribute value; empty means
	// DefaultSource.
	Source string
	// Progress, unless nil, is called from the discovering goroutine when
	// the walk starts and after each device it tried to poll.
	Progress func(discovery.Progress)
	// Dial opens a client to one agent; nil means NewClient, which speaks
	// SNMP over UDP. Tests and other transports replace it.
	Dial func(ctx context.Context, cfg Config, address string) (Client, error)
}

// Validate reports why c cannot start a discovery, as an error wrapping
// ErrConfig, or nil when it can. Discover calls it first.
func (c Config) Validate() error {
	if len(c.Seeds) == 0 {
		return fmt.Errorf("%w: no seed address", ErrConfig)
	}
	if c.HopLimit < 0 || c.MaxDevices < 0 || c.Retries < 0 || c.Timeout < 0 {
		return fmt.Errorf("%w: hop limit, max devices, retries and timeout must not be negative", ErrConfig)
	}
	switch c.Version {
	case V2c:
		if c.Community == "" {
			return fmt.Errorf("%w: SNMP v2c needs a community", ErrConfig)
		}
	case V3:
		u := c.USM
		if u.User == "" {
			return fmt.Errorf("%w: SNMP v3 needs a user", ErrConfig)
		}
		if _, ok := authProtocols[u.AuthProtocol]; !ok {
			return fmt.Errorf("%w: unknown authentication protocol %q", ErrConfig, u.AuthProtocol)
		}
		if _, ok := privProtocols[u.PrivProtocol]; !ok {
			return fmt.Errorf("%w: unknown privacy protocol %q", ErrConfig, u.PrivProtocol)
		}
		if u.PrivProtocol != NoPriv && u.AuthProtocol == NoAuth {
			return fmt.Errorf("%w: SNMP v3 privacy needs authentication", ErrConfig)
		}
		if u.AuthProtocol != NoAuth && u.AuthPassphrase == "" {
			return fmt.Errorf("%w: SNMP v3 authentication needs a passphrase", ErrConfig)
		}
		if u.PrivProtocol != NoPriv && u.PrivPassphrase == "" {
			return fmt.Errorf("%w: SNMP v3 privacy needs a passphrase", ErrConfig)
		}
	default:
		return fmt.Errorf("%w: unknown SNMP version %q", ErrConfig, c.Version)
	}
	return nil
}

// Result is what a discovery found; see discovery.Result.
type Result = discovery.Result

// DeviceError is the failure to poll the agent at Address.
type DeviceError = discovery.DeviceError

// Run returns the discovery cfg describes as a discovery.Run, whose Source
// is cfg.Source or DefaultSource.
func (c Config) Run() discovery.Run { return run{c} }

type run struct{ cfg Config }

func (r run) Source() string { return cmp.Or(r.cfg.Source, DefaultSource) }

func (r run) Discover(ctx context.Context) (discovery.Result, error) {
	return Discover(ctx, r.cfg)
}

type device struct {
	chassisID string
	sysName   string
	remName   string
	polled    string
	advert    string
	ownCaps   []byte
	remCaps   []byte
	ifaces    []string
	macs      map[string]string
}

type link struct {
	a, b     *device
	aIf, bIf string
}

type walker struct {
	cfg     Config
	devices map[string]*device
	order   []*device
	links   []link
	errs    []DeviceError
}

func (w *walker) device(chassisID string) *device {
	if d, ok := w.devices[chassisID]; ok {
		return d
	}
	d := &device{chassisID: chassisID, macs: map[string]string{}}
	w.devices[chassisID] = d
	w.order = append(w.order, d)
	return d
}

func (d *device) iface(p port) string {
	if !slices.Contains(d.ifaces, p.name) {
		d.ifaces = append(d.ifaces, p.name)
	}
	if p.mac != "" {
		d.macs[p.name] = p.mac
	}
	return p.name
}

// Discover walks the network that cfg describes. It returns an error only for
// an invalid cfg or when ctx ends; then the result holds what was found until
// then. A device that cannot be polled goes into Result.Errors and the walk
// goes on.
func Discover(ctx context.Context, cfg Config) (Result, error) {
	if err := cfg.Validate(); err != nil {
		return Result{}, err
	}
	cfg.Port = cmp.Or(cfg.Port, DefaultPort)
	cfg.Timeout = cmp.Or(cfg.Timeout, DefaultTimeout)
	cfg.Source = cmp.Or(cfg.Source, DefaultSource)
	if cfg.Dial == nil {
		cfg.Dial = NewClient
	}
	w := &walker{cfg: cfg, devices: map[string]*device{}}
	err := w.walk(ctx)
	return Result{Fragment: w.fragment(), Errors: w.errs}, err
}

type target struct {
	address string
	hops    int
}

func (w *walker) walk(ctx context.Context) error {
	var queue []target
	queued := map[string]bool{}
	enqueue := func(address string, hops int) {
		if !queued[address] {
			queued[address] = true
			queue = append(queue, target{address, hops})
		}
	}
	for _, s := range w.cfg.Seeds {
		enqueue(s, 0)
	}
	polled := map[string]bool{}
	answered, visited := 0, 0
	report := func() {
		if w.cfg.Progress != nil {
			w.cfg.Progress(discovery.Progress{Visited: visited, Total: visited + len(queue), Errors: slices.Clone(w.errs)})
		}
	}
	defer report()
	for len(queue) > 0 {
		report()
		if w.cfg.MaxDevices > 0 && answered >= w.cfg.MaxDevices {
			return nil
		}
		t := queue[0]
		queue = queue[1:]
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := w.poll(ctx, t.address)
		visited++
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			w.errs = append(w.errs, DeviceError{Address: t.address, Err: err})
			continue
		}
		answered++
		// One device can be reached under several management addresses.
		if polled[info.chassisID] {
			continue
		}
		polled[info.chassisID] = true
		d := w.device(info.chassisID)
		d.sysName = info.sysName
		d.ownCaps = info.caps
		d.polled = t.address
		for _, n := range info.neighbours {
			nd := w.device(n.chassisID)
			nd.remName = cmp.Or(nd.remName, n.sysName)
			nd.advert = cmp.Or(nd.advert, n.mgmt)
			if nd.remCaps == nil {
				nd.remCaps = n.caps
			}
			w.links = append(w.links, link{a: d, aIf: d.iface(n.local), b: nd, bIf: nd.iface(n.remote)})
			if t.hops < w.cfg.HopLimit && n.mgmt != "" && !polled[n.chassisID] {
				enqueue(n.mgmt, t.hops+1)
			}
		}
	}
	return nil
}

func (d *device) hostname() string {
	return cmp.Or(d.sysName, d.remName, d.chassisID)
}

// managementAddress drops the zone of a link-local address the device was
// polled through, such as eth0 in fe80::1%eth0: it names an interface of the
// machine running the discovery, not of the device, and stays in the run's
// seeds (NETMAP-R126).
func (d *device) managementAddress() string {
	if a, err := netip.ParseAddr(d.polled); err == nil {
		return a.WithZone("").String()
	}
	return d.advert
}

func (d *device) deviceType() string {
	caps := d.ownCaps
	if caps == nil {
		caps = d.remCaps
	}
	switch {
	case capability(caps, capBridge):
		return "switch"
	case capability(caps, capRouter):
		return "router"
	}
	return "server"
}

func hardwareAddressAttr(hw string) string {
	addr, err := net.ParseMAC(hw)
	if err != nil {
		return importer.HardwareAddressAttr
	}
	return importer.HardwareAddressAttrFor(addr)
}

func (w *walker) value(name, v string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Observed, Value: v, Source: w.cfg.Source}
}

func (w *walker) fragment() importer.Fragment {
	var frag importer.Fragment
	ifaceID := map[[2]string]graph.ID{}
	for _, d := range w.order {
		host := d.hostname()
		attrs := []graph.AttrValue{w.value("hostname", host), w.value("chassis-id", d.chassisID)}
		if m := d.managementAddress(); m != "" {
			attrs = append(attrs, w.value("management-address", m))
		}
		frag.Nodes = append(frag.Nodes, importer.NodeEntry{
			Node:  graph.Node{ID: graph.ID(fmt.Sprintf("device:%q", host)), Type: d.deviceType(), Layer: graph.Physical},
			Attrs: attrs,
		})
		for _, name := range d.ifaces {
			id := graph.ID(fmt.Sprintf("interface:%q:%q", host, name))
			ifaceID[[2]string{host, name}] = id
			attrs := []graph.AttrValue{w.value("device", host), w.value("name", name)}
			if hw := d.macs[name]; hw != "" {
				attrs = append(attrs, w.value(hardwareAddressAttr(hw), hw))
			}
			frag.Nodes = append(frag.Nodes, importer.NodeEntry{
				Node:  graph.Node{ID: id, Type: "interface", Layer: graph.Physical},
				Attrs: attrs,
			})
		}
	}
	seen := map[string]bool{}
	for _, l := range w.links {
		ends := [][2]string{{l.a.hostname(), l.aIf}, {l.b.hostname(), l.bIf}}
		if cmp.Or(cmp.Compare(ends[1][0], ends[0][0]), cmp.Compare(ends[1][1], ends[0][1])) < 0 {
			slices.Reverse(ends)
		}
		key := strings.Join([]string{ends[0][0], ends[0][1], ends[1][0], ends[1][1]}, "\x00")
		if seen[key] {
			continue
		}
		seen[key] = true
		frag.Links = append(frag.Links, importer.LinkEntry{
			Link: graph.Link{
				ID:    graph.ID(fmt.Sprintf("ethernet-link:%d", len(frag.Links))),
				Type:  "ethernet-link",
				Layer: graph.Physical,
				A:     ifaceID[ends[0]],
				B:     ifaceID[ends[1]],
			},
			Attrs: []graph.AttrValue{
				w.value("a-device", ends[0][0]),
				w.value("a-interface", ends[0][1]),
				w.value("b-device", ends[1][0]),
				w.value("b-interface", ends[1][1]),
			},
		})
	}
	return frag
}
