package importer

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
)

var (
	// ErrNilImporter reports registering a nil importer.
	ErrNilImporter = errors.New("nil importer")
	// ErrEmptyName reports registering an importer whose Name is empty.
	ErrEmptyName = errors.New("importer without name")
	// ErrDuplicateName reports registering an importer under a name the
	// registry already holds.
	ErrDuplicateName = errors.New("importer name already registered")
)

// Registry holds importers by name. It is safe for concurrent use. The zero
// value is an empty registry ready to use.
type Registry struct {
	mu        sync.RWMutex
	importers map[string]Importer
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{} }

// Register adds imp to the registry. It adds nothing and returns
// ErrNilImporter when imp is nil, ErrEmptyName when imp.Name() is empty, or
// ErrDuplicateName when the registry already holds an importer of that name.
func (r *Registry) Register(imp Importer) error {
	if imp == nil {
		return ErrNilImporter
	}
	name := imp.Name()
	if name == "" {
		return fmt.Errorf("%w: %T", ErrEmptyName, imp)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.importers[name]; ok {
		return fmt.Errorf("%w: %q", ErrDuplicateName, name)
	}
	if r.importers == nil {
		r.importers = make(map[string]Importer)
	}
	r.importers[name] = imp
	return nil
}

// Get returns the importer registered under name, and false when there is
// none.
func (r *Registry) Get(name string) (Importer, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	imp, ok := r.importers[name]
	return imp, ok
}

// List returns the registered importers sorted by name.
func (r *Registry) List() []Importer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Importer, 0, len(r.importers))
	for _, name := range slices.Sorted(maps.Keys(r.importers)) {
		out = append(out, r.importers[name])
	}
	return out
}

var defaultRegistry = NewRegistry()

// Default returns the registry that Register fills. Importer packages
// register into it from their init functions; a program that links them in
// hands Default to the merge engine and the web interface.
func Default() *Registry { return defaultRegistry }

// Register adds imp to the default registry, as Registry.Register does.
func Register(imp Importer) error { return defaultRegistry.Register(imp) }
