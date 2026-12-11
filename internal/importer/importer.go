// Package importer defines how netmap reads configurations and tool output:
// an Importer detects whether an input is in its format and turns the input
// into a Fragment, and a Registry holds the importers the merge engine and
// the web interface use.
//
// To add an importer, create a package that defines a type implementing
// Importer and registers a value of it, either into the default registry
// from the package's init function:
//
//	func init() {
//		if err := importer.Register(netplan{}); err != nil {
//			panic(err)
//		}
//	}
//
// or into a Registry that the caller builds and passes on. Nothing else
// changes: the merge engine and the web interface find the importer through
// the registry.
package importer

import (
	"errors"
	"fmt"
	"slices"

	"github.com/praetorianer777/netmap/internal/graph"
)

// Confidence says how sure an importer is that an input is in its format,
// from 0 (not its format) to 1 (certainly its format).
type Confidence float64

const (
	// None means the input is not in the importer's format.
	None Confidence = 0
	// Certain means the input is in the importer's format beyond doubt.
	Certain Confidence = 1
)

// Importer reads one input format, such as netplan YAML or the JSON output
// of `ip -j addr`.
type Importer interface {
	// Name identifies the importer, such as "netplan". It is unique within
	// a registry and stable across releases, because users pick an importer
	// by it.
	Name() string
	// Detect reports how confident the importer is that input is in its
	// format. It must be cheap, because every registered importer looks at
	// every input, and it must not fail or panic: an input it cannot read
	// gets None. It must not keep or change input.
	Detect(input []byte) Confidence
	// Import turns input into a fragment. source names where input came
	// from, such as "importer:netplan", and goes into the Source of every
	// attribute value the fragment carries. Import must not touch the graph
	// or keep or change input; merging the fragment is the merge engine's
	// job. It returns an error when input is not valid in its format.
	Import(input []byte, source string) (Fragment, error)
}

var (
	// ErrHostNeeded reports input that does not name the host it describes,
	// such as a netplan file, imported without a host name. The caller asks
	// the user for the name and imports again with it.
	ErrHostNeeded = errors.New("the input does not name its host; supply the host's name")
	// ErrHostMismatch reports a host name supplied for input that names a
	// different host.
	ErrHostMismatch = errors.New("the input names a different host than the one supplied")
	// ErrHostNotTaken reports a host name supplied to an importer that is
	// no HostImporter and so has no use for it.
	ErrHostNotTaken = errors.New("the importer takes no host name")
)

// HostImporter is an Importer that reads input which may not name the host
// it describes, such as netplan YAML or the output of `ip -j addr` run on
// the host itself. Its Import returns an error wrapping ErrHostNeeded for
// such input.
type HostImporter interface {
	Importer
	// ImportHost is Import with the name of the host input describes. The
	// name is the host's identity in the fragment. An empty host is
	// ErrHostNeeded for input that does not name its host; for input that
	// names one, a host that differs is ErrHostMismatch. Input that is not
	// valid in the format is reported before a missing host.
	ImportHost(input []byte, source, host string) (Fragment, error)
}

// ImportFor imports input with imp: with ImportHost when imp is a
// HostImporter, else with Import, which takes no host, so a non-empty host
// is an error wrapping ErrHostNotTaken.
func ImportFor(imp Importer, input []byte, source, host string) (Fragment, error) {
	if h, ok := imp.(HostImporter); ok {
		return h.ImportHost(input, source, host)
	}
	if host != "" {
		return Fragment{}, fmt.Errorf("%w: %s", ErrHostNotTaken, imp.Name())
	}
	return imp.Import(input, source)
}

// Fragment is what an import produces before it is merged into the graph:
// nodes and links with their initial attribute values, and rides-over
// relations among them. It is plain data and refers to no graph.
//
// The IDs in a fragment are local to it: they name elements so that links
// and rides-over relations can refer to them, and mean nothing outside the
// fragment. The merge engine maps them to graph IDs by the identity keys of
// the element types, so an importer need not know which elements the graph
// already holds.
type Fragment struct {
	Nodes     []NodeEntry
	Links     []LinkEntry
	RidesOver []RidesOver
	// Notes tell the user what the importer read but could not take in,
	// such as a file the input refers to; each is a sentence that names
	// the place in the input. They change nothing in the graph.
	Notes []string
}

// NodeEntry is a node of a fragment with its attribute values.
type NodeEntry struct {
	Node  graph.Node
	Attrs []graph.AttrValue
}

// LinkEntry is a link of a fragment with its attribute values. The link's
// A and B are IDs of nodes in the same fragment.
type LinkEntry struct {
	Link  graph.Link
	Attrs []graph.AttrValue
}

// RidesOver records that the fragment element Upper rides over the fragment
// element Lower, as graph.Graph.AddRidesOver does.
type RidesOver struct {
	Upper, Lower graph.ID
}

// DefaultNetwork is the isolated network of the IP addresses and subnets
// of an import that names none.
const DefaultNetwork = "default"

// networkTypes are the node types whose identity includes the isolated
// network they belong to.
var networkTypes = []string{"ip-address", "ip-subnet"}

// SetNetwork puts every IP address and subnet node of f into the isolated
// network named network, such as a site or a customer, or into
// DefaultNetwork when network is empty. It replaces each value of their
// attribute network, whatever the importer gave, and adds one, in the state
// and with the source of the node's first value, to a node that has none.
func (f *Fragment) SetNetwork(network string) {
	if network == "" {
		network = DefaultNetwork
	}
	for i := range f.Nodes {
		n := &f.Nodes[i]
		if !slices.Contains(networkTypes, n.Node.Type) || len(n.Attrs) == 0 {
			continue
		}
		found := false
		for j := range n.Attrs {
			if n.Attrs[j].Name == "network" {
				n.Attrs[j].Value = network
				found = true
			}
		}
		if !found {
			first := n.Attrs[0]
			n.Attrs = append(n.Attrs, graph.AttrValue{Name: "network", State: first.State, Value: network, Source: first.Source})
		}
	}
}
