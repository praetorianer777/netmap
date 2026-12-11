// Package types loads node and link types from definition files, so that a
// new kind of element needs a file, not a change to code or schema.
package types

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/praetorianer777/netmap/internal/graph"
)

var (
	// ErrMissingName reports a type or attribute without a name.
	ErrMissingName = errors.New("missing name")
	// ErrUnknownKind reports a kind other than "node" or "link".
	ErrUnknownKind = errors.New("unknown kind")
	// ErrUnknownIdentityKey reports an identity key that names no declared
	// attribute of its type.
	ErrUnknownIdentityKey = errors.New("identity key is not a declared attribute")
	// ErrMissingIdentity reports a type that names no identity key, so its
	// elements could not be recognised again on re-import.
	ErrMissingIdentity = errors.New("missing identity")
	// ErrEmptyIdentityKey reports an identity key that names no attribute.
	ErrEmptyIdentityKey = errors.New("identity key names no attribute")
	// ErrIdentityForm reports an identity that is neither a list of
	// attribute names nor a list of such lists.
	ErrIdentityForm = errors.New("identity must be a list of attribute names or a list of such lists")
	// ErrDuplicateType reports a type name defined more than once, in one
	// file or across files.
	ErrDuplicateType = errors.New("type defined twice")
	// ErrDuplicateAttribute reports an attribute declared twice in one type.
	ErrDuplicateAttribute = errors.New("attribute declared twice")
	// ErrOptionalIdentityAttribute reports an attribute of a type's first
	// identity key that the definition declares optional with
	// "required: false"; elements without it would have no stable identity.
	ErrOptionalIdentityAttribute = errors.New("attribute of the first identity key is declared optional")
	// ErrRedundantIdentityKey reports an identity key that contains every
	// attribute of another key of the same type, so it identifies nothing
	// the other does not.
	ErrRedundantIdentityKey = errors.New("identity key contains every attribute of another key")
	// ErrUnknownValueType reports an attribute whose value type is not one
	// of the value types this package defines.
	ErrUnknownValueType = errors.New("unknown value type")
	// ErrStrayFile reports a file in the type folder that is neither hidden
	// nor a type definition file, such as "README.md" or "router.YAML".
	ErrStrayFile = errors.New("not a type definition file")
	// ErrInvalidEnds reports ends that a node type declares, or that do not
	// pair declared attributes one to one.
	ErrInvalidEnds = errors.New("invalid ends")
)

// Kind says whether a type describes nodes or links.
type Kind string

const (
	Node Kind = "node"
	Link Kind = "link"
)

// Attribute is an attribute that elements of a type may carry.
type Attribute struct {
	Name        string
	Description string
	// Type is the value type of the attribute; it is String when the
	// definition names none.
	Type ValueType
	// Required marks an attribute that every element of the type must carry.
	// It is true for every attribute of the identity key of a type that has
	// only one, whether or not the definition marks it required.
	Required bool
}

// Type describes a kind of node or link, such as an SD-WAN edge or a
// ROADM degree.
type Type struct {
	Name  string
	Kind  Kind
	Layer graph.Layer
	// Attributes lists the declared attributes in file order.
	Attributes []Attribute
	// Identity lists the type's identity keys in file order. Each key names
	// one or more attributes, such as ["serial"] or ["hostname", "site"];
	// an element that carries values for every attribute of any one key is
	// identified by it. Identity is never empty and no key is empty. The
	// first key is the type's primary key.
	Identity [][]string
	// Ends pairs each attribute of a link type that describes the link's
	// end A with the attribute that describes the same at end B, such as
	// a-device with b-device. A link given with its ends in the opposite
	// order is the same link with the values of each pair swapped. Ends is
	// empty for node types and for link types whose direction matters.
	Ends [][2]string
}

func (t Type) clone() Type {
	t.Attributes = slices.Clone(t.Attributes)
	t.Identity = slices.Clone(t.Identity)
	for i, k := range t.Identity {
		t.Identity[i] = slices.Clone(k)
	}
	t.Ends = slices.Clone(t.Ends)
	return t
}

// Registry holds the node and link types loaded from definition files.
type Registry struct {
	nodes map[string]Type
	links map[string]Type
	// source maps each type name to the file that defines it.
	source map[string]string
}

// NodeType returns the node type called name.
func (r *Registry) NodeType(name string) (Type, bool) {
	t, ok := r.nodes[name]
	return t.clone(), ok
}

// LinkType returns the link type called name.
func (r *Registry) LinkType(name string) (Type, bool) {
	t, ok := r.links[name]
	return t.clone(), ok
}

// NodeTypes returns all node types, sorted by name.
func (r *Registry) NodeTypes() []Type { return sorted(r.nodes) }

// LinkTypes returns all link types, sorted by name.
func (r *Registry) LinkTypes() []Type { return sorted(r.links) }

func sorted(m map[string]Type) []Type {
	out := make([]Type, 0, len(m))
	for _, name := range slices.Sorted(maps.Keys(m)) {
		out = append(out, m[name].clone())
	}
	return out
}

type fileDoc struct {
	Types []typeDoc `yaml:"types"`
}

type typeDoc struct {
	Name       string      `yaml:"name"`
	Kind       string      `yaml:"kind"`
	Layer      string      `yaml:"layer"`
	Attributes []attrDoc   `yaml:"attributes"`
	Identity   identityDoc `yaml:"identity"`
	Ends       *endsDoc    `yaml:"ends"`
}

// endsDoc lists the attributes that describe end a and, in the same order,
// those that describe end b of a link type.
type endsDoc struct {
	A []string `yaml:"a"`
	B []string `yaml:"b"`
}

// identityDoc is the identity of a type as written in a definition file:
// either one key as a list of attribute names, such as [serial], or several
// keys as a list of such lists, such as [[serial], [hostname, site]]. The
// short form keeps every single-key definition written before types could
// have several keys valid.
type identityDoc [][]string

func (d *identityDoc) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode {
		return fmt.Errorf("line %d: %w", n.Line, ErrIdentityForm)
	}
	var keys [][]string
	if err := n.Decode(&keys); err == nil {
		*d = keys
		return nil
	}
	var key []string
	if err := n.Decode(&key); err != nil {
		return fmt.Errorf("line %d: %w", n.Line, ErrIdentityForm)
	}
	if len(key) > 0 {
		*d = [][]string{key}
	}
	return nil
}

type attrDoc struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Type        string `yaml:"type"`
	// Required is nil when the definition does not say, which is not the
	// same as declaring the attribute optional with "required: false".
	Required *bool `yaml:"required"`
}

// Load reads every file ending in .yaml or .yml in fsys and in all of its
// subdirectories and returns the types they define. Files and directories
// whose names start with a dot are skipped, and symbolic links to
// directories are not followed. Files are read in the order of
// fs.WalkDir. Any other entry that is neither hidden nor a directory, such
// as "README.md", "router.YAML" (extensions are case-sensitive) or a
// symbolic link to a directory, is a stray file: it is not read, and Load
// then returns no registry and one error per stray file, in path order,
// that names it and wraps ErrStrayFile (NETMAP-R115). A file holds a list
// under the key "types" and may contain several YAML documents. Unknown fields are an error. Load
// returns no registry if any definition is invalid. It reads every file
// regardless and joins one error per invalid definition, or per file that
// cannot be read or parsed; each names the file by its slash-separated
// path within fsys, such as "optical/fibre.yaml", and the type, and wraps ErrMissingName, ErrUnknownKind, graph.ErrInvalidLayer,
// ErrUnknownValueType, ErrMissingIdentity, ErrIdentityForm,
// ErrEmptyIdentityKey, ErrUnknownIdentityKey, ErrOptionalIdentityAttribute,
// ErrRedundantIdentityKey, ErrInvalidEnds, ErrDuplicateType or
// ErrDuplicateAttribute.
func Load(fsys fs.FS) (*Registry, error) {
	var files, stray []string
	err := fs.WalkDir(fsys, ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := e.Name()
		if path != "." && strings.HasPrefix(name, ".") {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case e.IsDir():
		case strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml"):
			files = append(files, path)
		default:
			stray = append(stray, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read type definitions: %w", err)
	}
	// fs.WalkDir orders each directory by entry name, which puts "a/b"
	// before "a.txt"; callers get plain path order.
	slices.Sort(stray)
	r := &Registry{nodes: map[string]Type{}, links: map[string]Type{}}
	definedIn := map[string]string{}
	var errs []error
	for _, path := range stray {
		errs = append(errs, fmt.Errorf("%s: %w", path, ErrStrayFile))
	}
	for _, name := range files {
		docs, err := readFile(fsys, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for i, d := range docs {
			t, err := d.parse()
			if err != nil {
				label := fmt.Sprintf("type %q", d.Name)
				if d.Name == "" {
					label = fmt.Sprintf("type #%d", i+1)
				}
				errs = append(errs, fmt.Errorf("%s: %s: %w", name, label, err))
				continue
			}
			// Names are unique across kinds so that a type name alone is
			// never ambiguous in files, messages or the user interface.
			if prev, ok := definedIn[t.Name]; ok {
				errs = append(errs, fmt.Errorf("%s: type %q: %w (first in %s)", name, t.Name, ErrDuplicateType, prev))
				continue
			}
			definedIn[t.Name] = name
			if t.Kind == Node {
				r.nodes[t.Name] = t
			} else {
				r.links[t.Name] = t
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	r.source = definedIn
	return r, nil
}

func readFile(fsys fs.FS, name string) ([]typeDoc, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf("read type definitions: %w", err)
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	var all []typeDoc
	for {
		var doc fileDoc
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return all, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		all = append(all, doc.Types...)
	}
}

func (d typeDoc) parse() (Type, error) {
	if d.Name == "" {
		return Type{}, ErrMissingName
	}
	kind := Kind(d.Kind)
	if kind != Node && kind != Link {
		return Type{}, fmt.Errorf("%w: %q", ErrUnknownKind, d.Kind)
	}
	layer, err := graph.ParseLayer(d.Layer)
	if err != nil {
		return Type{}, err
	}
	t := Type{Name: d.Name, Kind: kind, Layer: layer}
	declared := map[string]bool{}
	optional := map[string]bool{}
	for i, a := range d.Attributes {
		if a.Name == "" {
			return Type{}, fmt.Errorf("attribute #%d: %w", i+1, ErrMissingName)
		}
		if declared[a.Name] {
			return Type{}, fmt.Errorf("%w: %q", ErrDuplicateAttribute, a.Name)
		}
		declared[a.Name] = true
		required := a.Required != nil && *a.Required
		optional[a.Name] = a.Required != nil && !*a.Required
		vt, err := ParseValueType(a.Type)
		if err != nil {
			return Type{}, fmt.Errorf("attribute %q: %w", a.Name, err)
		}
		t.Attributes = append(t.Attributes, Attribute{Name: a.Name, Description: a.Description, Type: vt, Required: required})
	}
	if len(d.Identity) == 0 {
		return Type{}, ErrMissingIdentity
	}
	for i, key := range d.Identity {
		if len(key) == 0 {
			return Type{}, fmt.Errorf("identity key #%d: %w", i+1, ErrEmptyIdentityKey)
		}
		for _, k := range key {
			if !declared[k] {
				return Type{}, fmt.Errorf("identity key #%d: %w: %q", i+1, ErrUnknownIdentityKey, k)
			}
			if i == 0 && optional[k] {
				return Type{}, fmt.Errorf("identity key #1 %v: %w: %q", key, ErrOptionalIdentityAttribute, k)
			}
		}
		for j, prev := range t.Identity {
			if containsAll(key, prev) || containsAll(prev, key) {
				return Type{}, fmt.Errorf("identity key #%d %v and key #%d %v: %w", j+1, prev, i+1, key, ErrRedundantIdentityKey)
			}
		}
		t.Identity = append(t.Identity, slices.Clone(key))
	}
	// With several keys an element may be identified by any one of them
	// (NETMAP-R56), so only the attributes of a sole key are required.
	for i, a := range t.Attributes {
		if len(t.Identity) == 1 && slices.Contains(t.Identity[0], a.Name) {
			t.Attributes[i].Required = true
		}
	}
	if d.Ends != nil {
		ends, err := d.Ends.parse(kind, declared)
		if err != nil {
			return Type{}, err
		}
		t.Ends = ends
	}
	return t, nil
}

func (d endsDoc) parse(kind Kind, declared map[string]bool) ([][2]string, error) {
	if kind != Link {
		return nil, fmt.Errorf("%w: only link types have ends", ErrInvalidEnds)
	}
	if len(d.A) == 0 || len(d.A) != len(d.B) {
		return nil, fmt.Errorf("%w: a names %d attributes, b names %d; both must name the same number, at least one", ErrInvalidEnds, len(d.A), len(d.B))
	}
	named := map[string]bool{}
	var out [][2]string
	for i := range d.A {
		for _, name := range []string{d.A[i], d.B[i]} {
			if !declared[name] {
				return nil, fmt.Errorf("%w: %q is not a declared attribute", ErrInvalidEnds, name)
			}
			if named[name] {
				return nil, fmt.Errorf("%w: %q is named twice", ErrInvalidEnds, name)
			}
			named[name] = true
		}
		out = append(out, [2]string{d.A[i], d.B[i]})
	}
	return out, nil
}

func containsAll(key, other []string) bool {
	for _, a := range other {
		if !slices.Contains(key, a) {
			return false
		}
	}
	return true
}
