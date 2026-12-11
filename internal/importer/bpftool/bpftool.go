// Package bpftool imports the JSON output of `bpftool net show -j` (also
// `bpftool net -j`, with or without -p) of a Linux host into a fragment of
// observed values: the host as a server, each interface that has an eBPF
// program attached as an interface, and each XDP and tc program as an
// ebpf-program that rides over its interface.
//
// The values are observed because bpftool reports what is attached on the
// running host.
//
// A program's hook says where it is attached: xdp, tc-ingress and
// tc-egress for programs behind the clsact (or ingress) qdisc, and
// tcx-ingress and tcx-egress for programs attached through tcx. A tc
// filter on a classful qdisc, whose kind bpftool prints as the bare qdisc
// name, acts on egress and gets tc-egress. An XDP program carries its mode
// (driver, generic or offload); an interface with programs in several XDP
// modes at once, which bpftool lists under multi_attachments, gets one
// ebpf-program per mode.
//
// The kernel gives a program a new ID each time it is loaded, so the ID
// is only the attribute program-id and not part of the identity. The
// identity is the host, the interface, the hook and the program's position
// on the hook, counted from 1 in the order bpftool lists the programs,
// which is the order the kernel runs them for tc and tcx; the name cannot
// serve, because bpftool prints none for XDP and two programs on one hook
// may share one. Reloading a program, or replacing it with another one at
// the same place on the same interface and hook, therefore updates
// program-id (and program-name) on the existing node. libbpf names a tc filter "<program>:[<id>]"; the
// importer drops that ID suffix from program-name so that the name, too,
// stays put across reloads.
//
// Not imported: the flow_dissector and netfilter sections, prog_flags,
// link_flags, link IDs and the actions of tc filters.
//
// The output does not name its host, so the importer is an
// importer.HostImporter: the caller supplies the host's name to ImportHost,
// and it becomes the server's hostname and the device of its interfaces and
// programs.
package bpftool

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

// Name is the name the importer registers under.
const Name = "bpftool"

// detected is the confidence Detect gives bpftool output: high, but below
// Certain, because another JSON document could share the keys.
const detected importer.Confidence = 0.9

// ErrInvalid reports input that is not valid `bpftool net -j` output.
var ErrInvalid = errors.New("invalid bpftool net output")

// Hooks, the values of the ebpf-program attribute "hook".
const (
	HookXDP        = "xdp"
	HookTCIngress  = "tc-ingress"
	HookTCEgress   = "tc-egress"
	HookTCXIngress = "tcx-ingress"
	HookTCXEgress  = "tcx-egress"
)

// Importer reads the JSON output of `bpftool net show`. Its zero value is
// ready to use.
type Importer struct{}

func init() {
	if err := importer.Register(Importer{}); err != nil {
		panic(err)
	}
}

// Name returns "bpftool".
func (Importer) Name() string { return Name }

// Detect reports high confidence for a JSON array whose first entry is an
// object with an "xdp" or "tc" key, and None for anything else.
func (Importer) Detect(input []byte) importer.Confidence {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return importer.None
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(trimmed, &entries); err != nil || len(entries) == 0 {
		return importer.None
	}
	var first map[string]json.RawMessage
	if err := json.Unmarshal(entries[0], &first); err != nil {
		return importer.None
	}
	if first["xdp"] == nil && first["tc"] == nil {
		return importer.None
	}
	return detected
}

type section struct {
	XDP []*xdpEntry `json:"xdp"`
	TC  []*tcEntry  `json:"tc"`
}

type xdpEntry struct {
	Devname string     `json:"devname"`
	Mode    string     `json:"mode"`
	ID      *uint64    `json:"id"`
	Name    string     `json:"name"`
	Multi   []xdpEntry `json:"multi_attachments"`
}

type tcEntry struct {
	Devname string  `json:"devname"`
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	ID      *uint64 `json:"id"`
	ProgID  *uint64 `json:"prog_id"`
}

type program struct {
	iface, hook, mode, name string
	id                      *uint64
}

var libbpfIDSuffix = regexp.MustCompile(`:\[[0-9]+\]$`)

func tcHook(kind string) (string, bool) {
	switch kind {
	case "tcx/ingress":
		return HookTCXIngress, true
	case "tcx/egress":
		return HookTCXEgress, true
	case "":
		return "", false
	}
	qdisc, dir, found := strings.Cut(kind, "/")
	switch {
	case !found && kind != "ingress":
		return HookTCEgress, true
	case !found:
		return HookTCIngress, true
	case qdisc == "":
		return "", false
	case dir == "ingress":
		return HookTCIngress, true
	case dir == "egress":
		return HookTCEgress, true
	}
	return "", false
}

type builder struct {
	source   string
	host     string
	frag     importer.Fragment
	ifaceID  map[string]graph.ID
	position map[[2]string]int
}

func (b *builder) value(name, v string) graph.AttrValue {
	return graph.AttrValue{Name: name, State: graph.Observed, Value: v, Source: b.source}
}

// Import turns `bpftool net show -j` output into a fragment whose values
// are all observed and carry source; see the package documentation for
// the mapping. Because the output does not name its host, it returns an
// error wrapping importer.ErrHostNeeded for every valid input; use
// ImportHost.
func (imp Importer) Import(input []byte, source string) (importer.Fragment, error) {
	return imp.ImportHost(input, source, "")
}

// ImportHost turns `bpftool net show -j` output of the host named host into
// a fragment. It returns an error wrapping ErrInvalid when input is not a
// JSON array of objects, the xdp or tc section is not an array of objects,
// an entry has no devname, or a tc entry has no or an unknown kind, and
// else importer.ErrHostNeeded when host is empty.
func (Importer) ImportHost(input []byte, source, host string) (importer.Fragment, error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(input, &raws); err != nil {
		return importer.Fragment{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if raws == nil {
		return importer.Fragment{}, fmt.Errorf("%w: not a JSON array", ErrInvalid)
	}
	var progs []program
	for i, raw := range raws {
		var s *section
		if err := json.Unmarshal(raw, &s); err != nil {
			return importer.Fragment{}, fmt.Errorf("%w: entry %d: %w", ErrInvalid, i, err)
		}
		if s == nil {
			return importer.Fragment{}, fmt.Errorf("%w: entry %d is not an object", ErrInvalid, i)
		}
		for j, x := range s.XDP {
			if x == nil || x.Devname == "" {
				return importer.Fragment{}, fmt.Errorf("%w: entry %d: xdp %d has no devname", ErrInvalid, i, j)
			}
			if x.Multi == nil {
				progs = append(progs, program{iface: x.Devname, hook: HookXDP, mode: x.Mode, name: x.Name, id: x.ID})
				continue
			}
			for _, m := range x.Multi {
				progs = append(progs, program{iface: x.Devname, hook: HookXDP, mode: m.Mode, name: m.Name, id: m.ID})
			}
		}
		for j, t := range s.TC {
			if t == nil || t.Devname == "" {
				return importer.Fragment{}, fmt.Errorf("%w: entry %d: tc %d has no devname", ErrInvalid, i, j)
			}
			hook, ok := tcHook(t.Kind)
			if !ok {
				return importer.Fragment{}, fmt.Errorf("%w: entry %d: tc %d on %q has kind %q", ErrInvalid, i, j, t.Devname, t.Kind)
			}
			id := t.ProgID
			if id == nil {
				id = t.ID
			}
			progs = append(progs, program{iface: t.Devname, hook: hook, name: libbpfIDSuffix.ReplaceAllString(t.Name, ""), id: id})
		}
	}

	b := &builder{source: source, host: host, ifaceID: map[string]graph.ID{}, position: map[[2]string]int{}}
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: "server", Type: "server", Layer: graph.Physical},
		Attrs: []graph.AttrValue{b.value("hostname", host)},
	})
	for _, p := range progs {
		b.addProgram(p)
	}
	if host == "" {
		return importer.Fragment{}, importer.ErrHostNeeded
	}
	return b.frag, nil
}

func (b *builder) iface(name string) graph.ID {
	if id, ok := b.ifaceID[name]; ok {
		return id
	}
	id := graph.ID("interface:" + name)
	b.ifaceID[name] = id
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: id, Type: "interface", Layer: graph.Physical},
		Attrs: []graph.AttrValue{b.value("device", b.host), b.value("name", name)},
	})
	return id
}

func (b *builder) addProgram(p program) {
	lower := b.iface(p.iface)
	key := [2]string{p.iface, p.hook}
	b.position[key]++
	pos := strconv.Itoa(b.position[key])
	attrs := []graph.AttrValue{
		b.value("device", b.host),
		b.value("interface", p.iface),
		b.value("hook", p.hook),
		b.value("position", pos),
	}
	if p.mode != "" {
		attrs = append(attrs, b.value("mode", p.mode))
	}
	if p.name != "" {
		attrs = append(attrs, b.value("program-name", p.name))
	}
	if p.id != nil {
		attrs = append(attrs, b.value("program-id", strconv.FormatUint(*p.id, 10)))
	}
	id := graph.ID("ebpf-program:" + p.iface + ":" + p.hook + ":" + pos)
	b.frag.Nodes = append(b.frag.Nodes, importer.NodeEntry{
		Node:  graph.Node{ID: id, Type: "ebpf-program", Layer: graph.L2},
		Attrs: attrs,
	})
	b.frag.RidesOver = append(b.frag.RidesOver, importer.RidesOver{Upper: id, Lower: lower})
}

// Kind returns "net": the importer reads `bpftool net show -j` only.
func (Importer) Kind([]byte) string { return "net" }
