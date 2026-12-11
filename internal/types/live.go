package types

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
)

// ErrBuiltinType reports a user type that has the name of a built-in type.
// Built-in types cannot be replaced.
var ErrBuiltinType = errors.New("name of a built-in type")

// DefaultPollInterval is how often Live.Watch looks for changes in the type
// folder unless WatchOptions sets another interval.
const DefaultPollInterval = 2 * time.Second

var builtin = sync.OnceValues(Builtin)

// WithBuiltins loads the user type definitions in fsys with Load and adds
// the built-in types to them. It returns no registry if Load fails or if a
// user type has the name of a built-in type; the error then wraps
// ErrBuiltinType once per such type and names the file that defines it.
// Stray lists the stray files of fsys.
func WithBuiltins(fsys fs.FS) (*Registry, error) {
	user, err := Load(fsys)
	if err != nil {
		return nil, err
	}
	return withBuiltins(user)
}

func withBuiltins(user *Registry) (*Registry, error) {
	b, err := builtin()
	if err != nil {
		return nil, fmt.Errorf("built-in types: %w", err)
	}
	var clashes []error
	for _, name := range slices.Sorted(maps.Keys(user.source)) {
		if _, ok := b.anyType(name); ok {
			clashes = append(clashes, fmt.Errorf("%s: type %q: %w", user.source[name], name, ErrBuiltinType))
		}
	}
	if len(clashes) > 0 {
		return nil, errors.Join(clashes...)
	}
	r := &Registry{
		nodes:  maps.Clone(b.nodes),
		links:  maps.Clone(b.links),
		stray:  user.stray,
		source: user.source,
	}
	maps.Copy(r.nodes, user.nodes)
	maps.Copy(r.links, user.links)
	return r, nil
}

// LoadDir loads the type definitions in the folder dir together with the
// built-in types, as WithBuiltins does. A dir that does not exist holds no
// user types, so LoadDir returns the built-in types alone.
func LoadDir(dir string) (*Registry, error) {
	fi, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return withBuiltins(&Registry{})
	case err != nil:
		return nil, fmt.Errorf("read type definitions: %w", err)
	case !fi.IsDir():
		return nil, fmt.Errorf("read type definitions: %s is not a folder", dir)
	}
	return WithBuiltins(os.DirFS(dir))
}

// Live is a graph.Types whose types can be replaced while it is in use: a
// graph built on a Live sees the types of the registry stored last. It is
// safe for concurrent use.
type Live struct {
	dir     string
	current atomic.Pointer[Registry]
	// loaded is the fingerprint of dir taken before the current registry
	// was read, so a change made while it was read is still picked up.
	loaded string
}

var _ graph.Types = (*Live)(nil)

// OpenDir loads the type folder dir with LoadDir and returns a Live
// holding the result, ready to Watch dir.
func OpenDir(dir string) (*Live, error) {
	fp := fingerprint(dir)
	r, err := LoadDir(dir)
	if err != nil {
		return nil, err
	}
	l := &Live{dir: dir, loaded: fp}
	l.current.Store(r)
	return l, nil
}

// Registry returns the registry in use.
func (l *Live) Registry() *Registry { return l.current.Load() }

// HasNodeType reports whether name is a node type in the registry in use.
func (l *Live) HasNodeType(name string) bool { return l.Registry().HasNodeType(name) }

// HasLinkType reports whether name is a link type in the registry in use.
func (l *Live) HasLinkType(name string) bool { return l.Registry().HasLinkType(name) }

// TypeLayer is Registry.TypeLayer of the registry in use.
func (l *Live) TypeLayer(typeName string) (graph.Layer, bool) {
	return l.Registry().TypeLayer(typeName)
}

// AttrCheck is Registry.AttrCheck of the registry in use.
func (l *Live) AttrCheck(typeName, attr string) (func(value string) error, bool) {
	return l.Registry().AttrCheck(typeName, attr)
}

// AttrEqual is Registry.AttrEqual of the registry in use.
func (l *Live) AttrEqual(typeName, attr string) (func(a, b string) bool, bool) {
	return l.Registry().AttrEqual(typeName, attr)
}

// Required is Registry.Required of the registry in use.
func (l *Live) Required(typeName string) []string { return l.Registry().Required(typeName) }

// Change lists the type names that a reload added, removed or changed,
// each sorted.
type Change struct {
	Added, Removed, Changed []string
}

// Empty reports whether the reload changed no type.
func (c Change) Empty() bool {
	return len(c.Added)+len(c.Removed)+len(c.Changed) == 0
}

// String describes c, such as "added dwdm-shelf; removed sdwan-edge".
func (c Change) String() string {
	if c.Empty() {
		return "no type changed"
	}
	var parts []string
	for _, p := range []struct {
		verb  string
		names []string
	}{{"added", c.Added}, {"removed", c.Removed}, {"changed", c.Changed}} {
		if len(p.names) > 0 {
			parts = append(parts, p.verb+" "+strings.Join(p.names, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

func diff(old, new *Registry) Change {
	var c Change
	before, after := old.all(), new.all()
	for _, name := range slices.Sorted(maps.Keys(after)) {
		prev, ok := before[name]
		switch {
		case !ok:
			c.Added = append(c.Added, name)
		case !reflect.DeepEqual(prev, after[name]):
			c.Changed = append(c.Changed, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[name]; !ok {
			c.Removed = append(c.Removed, name)
		}
	}
	return c
}

func (r *Registry) all() map[string]Type {
	m := maps.Clone(r.nodes)
	maps.Copy(m, r.links)
	return m
}

// WatchOptions configures Live.Watch.
type WatchOptions struct {
	// Interval is how often the folder is checked; DefaultPollInterval
	// when zero.
	Interval time.Duration
	// OnReload, if set, is called after a new set of types is in use.
	OnReload func(Change)
	// OnError, if set, is called when a changed folder holds an invalid set
	// of types, which is then not used.
	OnError func(error)
}

// Watch checks the type folder of l for changes until ctx is done and
// reloads it with LoadDir after each change. A change counts once the
// folder has stayed the same for one further interval, so a burst of
// writes, such as an editor saving several files, causes one reload. A
// valid new set replaces the registry in use and is reported to OnReload;
// an invalid one leaves the registry in use unchanged and is reported to
// OnError, once per state of the folder. A folder that disappears holds no
// user types. Only one Watch may run per Live.
func (l *Live) Watch(ctx context.Context, opts WatchOptions) {
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultPollInterval
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	applied, last := l.loaded, l.loaded
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		fp := fingerprint(l.dir)
		settled := fp == last
		last = fp
		if !settled || fp == applied {
			continue
		}
		applied = fp
		r, err := LoadDir(l.dir)
		if err != nil {
			if opts.OnError != nil {
				opts.OnError(err)
			}
			continue
		}
		old := l.current.Swap(r)
		if opts.OnReload != nil {
			opts.OnReload(diff(old, r))
		}
	}
}

// fingerprint hashes the paths and contents of the files in dir that Load
// considers, so that any change to what Load would see changes it. Content
// is hashed rather than compared by modification time because coarse
// timestamps can hide a quick second save of the same size.
func fingerprint(dir string) string {
	h := sha256.New()
	fsys := os.DirFS(dir)
	err := fs.WalkDir(fsys, ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != "." && strings.HasPrefix(e.Name(), ".") {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
		}
		fmt.Fprintf(h, "%q\n", path)
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			fmt.Fprintf(h, "error %v\n", err)
			return nil
		}
		fmt.Fprintf(h, "%d\n", len(data))
		h.Write(data)
		return nil
	})
	if err != nil {
		fmt.Fprintf(h, "error %v\n", err)
	}
	return string(h.Sum(nil))
}
