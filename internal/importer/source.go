package importer

import "strings"

// KindImporter is an Importer that reads more than one kind of input, such
// as the output of `ip -j link` and of `ip -j addr`, or that names the one
// kind it reads, so that imports of different kinds for the same host get
// different sources.
type KindImporter interface {
	Importer
	// Kind names the kind of input, such as "link" or "addr": a short word
	// without colons that is the same for every input of that kind,
	// whatever it holds. It is asked only about input the importer detects
	// and must not fail or panic.
	Kind(input []byte) string
}

// Placeholders of Source for an importer that takes no host or names no
// kind.
const (
	NoHost      = "-"
	DefaultKind = "input"
)

// Source returns the source of an import of input by imp for host when the
// caller names none: "importer:<name>:<host>:<kind>", such as
// "importer:iproute2:web01:addr". The kind is imp's Kind for a
// KindImporter and DefaultKind for any other; the host is lower case,
// because host names are, and an empty host is NoHost.
// Imports by the same importer of the same kind of input for the same host
// share their source, so that a re-import replaces what the earlier one
// reported and nothing else; the name of an uploaded file plays no part.
func Source(imp Importer, input []byte, host string) string {
	kind := DefaultKind
	if k, ok := imp.(KindImporter); ok {
		if v := strings.TrimSpace(k.Kind(input)); v != "" {
			kind = v
		}
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		host = NoHost
	}
	return "importer:" + imp.Name() + ":" + host + ":" + kind
}
