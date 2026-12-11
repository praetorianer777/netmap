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

// FileImporter is an Importer whose input is a configuration file of which
// one host may have several, such as two netplan files, or
// /etc/network/interfaces and a file from interfaces.d. Source tells such
// files apart by their base name.
type FileImporter interface {
	Importer
	// ReadsConfigFiles marks the importer; it does nothing.
	ReadsConfigFiles()
}

// Placeholders of Source for an importer that takes no host or names no
// kind.
const (
	NoHost      = "-"
	DefaultKind = "input"
)

// Origin is what Source knows about an import besides its input.
type Origin struct {
	// Host is the host or cluster the input describes, empty for an
	// importer that takes none.
	Host string
	// Network is the isolated network the import names, empty or
	// DefaultNetwork for none.
	Network string
	// File is the name of the file the input came from, empty when it is
	// unknown. Only its base name counts, and only for a FileImporter.
	File string
}

// Source returns the source of an import of input by imp when the caller
// names none: "importer:<name>:<host>:<kind>", such as
// "importer:iproute2:web01:addr", followed by ":<network>" when o names a
// network other than DefaultNetwork, such as
// "importer:iproute2:web01:addr:site-a".
//
// The kind is imp's Kind for a KindImporter and DefaultKind for any other.
// For a FileImporter, a file's base name follows it after a slash, such as
// "config/01-netcfg.yaml". The host is lower case, because host names are,
// and an empty host is NoHost. Colons in the parts become underscores.
//
// Imports by the same importer of the same kind of input for the same host,
// file and network share their source, so that a re-import replaces what
// the earlier one reported and nothing else. A file name never makes the
// source on its own.
func Source(imp Importer, input []byte, o Origin) string {
	kind := DefaultKind
	if k, ok := imp.(KindImporter); ok {
		if v := part(k.Kind(input)); v != "" {
			kind = v
		}
	}
	if _, ok := imp.(FileImporter); ok {
		if base := baseName(o.File); base != "" {
			kind += "/" + base
		}
	}
	host := part(strings.ToLower(o.Host))
	if host == "" {
		host = NoHost
	}
	s := "importer:" + imp.Name() + ":" + host + ":" + kind
	if n := part(o.Network); n != "" && n != DefaultNetwork {
		s += ":" + n
	}
	return s
}

func part(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), ":", "_")
}

// baseName returns the last element of a path with slashes or, as browsers
// on Windows may send it, backslashes.
func baseName(name string) string {
	name = strings.TrimSpace(name)
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if name == "." || name == ".." {
		return ""
	}
	return part(name)
}
