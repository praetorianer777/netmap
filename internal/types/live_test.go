package types

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

type reloadEvent struct {
	change Change
	err    error
}

// writeAtomic writes through a hidden temporary file, which the watcher
// ignores, so that it never sees a half-written file.
func writeAtomic(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

func watch(t *testing.T, l *Live) <-chan reloadEvent {
	t.Helper()
	events := make(chan reloadEvent, 16)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Watch(ctx, WatchOptions{
			Interval: 10 * time.Millisecond,
			OnReload: func(c Change) { events <- reloadEvent{change: c} },
			OnError:  func(err error) { events <- reloadEvent{err: err} },
		})
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return events
}

func next(t *testing.T, events <-chan reloadEvent) reloadEvent {
	t.Helper()
	select {
	case e := <-events:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no reload within 5s")
		return reloadEvent{}
	}
}

func wantReload(t *testing.T, events <-chan reloadEvent, want Change) {
	t.Helper()
	e := next(t, events)
	if e.err != nil {
		t.Fatalf("reload failed: %v", e.err)
	}
	if !slices.Equal(e.change.Added, want.Added) || !slices.Equal(e.change.Removed, want.Removed) ||
		!slices.Equal(e.change.Changed, want.Changed) {
		t.Fatalf("change = %+v, want %+v", e.change, want)
	}
}

func wantReloadError(t *testing.T, events <-chan reloadEvent, mentions string) error {
	t.Helper()
	e := next(t, events)
	if e.err == nil {
		t.Fatalf("reload succeeded with %v, want an error", e.change)
	}
	if !strings.Contains(e.err.Error(), mentions) {
		t.Errorf("error %q does not mention %q", e.err, mentions)
	}
	return e.err
}

func contains(s, sub string) bool {
	return len(sub) == 0 || slices.Contains(splitAll(s, len(sub)), sub)
}

func splitAll(s string, n int) []string {
	var out []string
	for i := 0; i+n <= len(s); i++ {
		out = append(out, s[i:i+n])
	}
	return out
}

func wantTypes(t *testing.T, l *Live, have, lack []string) {
	t.Helper()
	for _, name := range have {
		if !l.HasNodeType(name) && !l.HasLinkType(name) {
			t.Errorf("type %q missing", name)
		}
	}
	for _, name := range lack {
		if l.HasNodeType(name) || l.HasLinkType(name) {
			t.Errorf("type %q present, want it gone", name)
		}
	}
}

func TestTypesReloadedOnChange(t *testing.T) {
	req.Verifies(t, "NETMAP-R57")

	dir := t.TempDir()
	writeAtomic(t, filepath.Join(dir, "sdwan-edge.yaml"), typeFile("sdwan-edge", "node"))
	l, err := OpenDir(dir)
	if err != nil {
		t.Fatalf("OpenDir: %v", err)
	}
	wantTypes(t, l, []string{"sdwan-edge", "router", "bgp-session"}, []string{"dwdm-shelf"})
	g := graph.New(l)
	if err := g.AddNode(graph.Node{ID: "s1", Type: "dwdm-shelf", Layer: graph.L3}); !errors.Is(err, graph.ErrUndefinedType) {
		t.Fatalf("node of a type not yet defined: got %v, want ErrUndefinedType", err)
	}
	events := watch(t, l)

	writeAtomic(t, filepath.Join(dir, "optical", "dwdm-shelf.yaml"), typeFile("dwdm-shelf", "node"))
	wantReload(t, events, Change{Added: []string{"dwdm-shelf"}})
	wantTypes(t, l, []string{"sdwan-edge", "dwdm-shelf", "router"}, nil)
	if err := g.AddNode(graph.Node{ID: "s1", Type: "dwdm-shelf", Layer: graph.L3},
		graph.AttrValue{Name: "id", State: graph.Intended, Value: "s1", Source: "user:alice"}); err != nil {
		t.Fatalf("node of the new type in a graph built before the reload: %v", err)
	}

	broken := filepath.Join(dir, "broken.yaml")
	writeAtomic(t, broken, "types:\n  - name: broken\n    kind: gadget\n")
	wantReloadError(t, events, "broken.yaml")
	wantTypes(t, l, []string{"sdwan-edge", "dwdm-shelf", "router"}, []string{"broken"})

	writeAtomic(t, broken, typeFile("vpn-tunnel", "link"))
	wantReload(t, events, Change{Added: []string{"vpn-tunnel"}})
	wantTypes(t, l, []string{"sdwan-edge", "dwdm-shelf", "vpn-tunnel", "router"}, nil)

	clash := filepath.Join(dir, "router.yaml")
	writeAtomic(t, clash, typeFile("router", "node"))
	err = wantReloadError(t, events, "router.yaml")
	if !errors.Is(err, ErrBuiltinType) {
		t.Errorf("user type named like a built-in: got %v, want ErrBuiltinType", err)
	}
	wantTypes(t, l, []string{"sdwan-edge", "dwdm-shelf", "vpn-tunnel"}, nil)
	if r, ok := l.Registry().NodeType("router"); !ok || r.Layer != graph.Physical {
		t.Errorf("router after a rejected override = %+v, %v; want the built-in", r, ok)
	}
	if err := os.Remove(clash); err != nil {
		t.Fatal(err)
	}
	wantReload(t, events, Change{})

	if err := os.Remove(filepath.Join(dir, "sdwan-edge.yaml")); err != nil {
		t.Fatal(err)
	}
	wantReload(t, events, Change{Removed: []string{"sdwan-edge"}})
	wantTypes(t, l, []string{"dwdm-shelf", "vpn-tunnel", "router"}, []string{"sdwan-edge"})
}

func TestTypesReloadAfterBurstOnce(t *testing.T) {
	dir := t.TempDir()
	l, err := OpenDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan reloadEvent, 16)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Watch(ctx, WatchOptions{
			Interval: 200 * time.Millisecond,
			OnReload: func(c Change) { events <- reloadEvent{change: c} },
			OnError:  func(err error) { events <- reloadEvent{err: err} },
		})
	}()
	defer func() { cancel(); <-done }()

	for _, name := range []string{"a", "b", "c"} {
		writeAtomic(t, filepath.Join(dir, name+".yaml"), typeFile(name, "node"))
	}
	wantReload(t, events, Change{Added: []string{"a", "b", "c"}})
	select {
	case e := <-events:
		t.Errorf("second reload after one burst: %+v", e)
	case <-time.After(500 * time.Millisecond):
	}
}

func TestLoadDirMissingFolderHasBuiltinsOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "types")
	l, err := OpenDir(dir)
	if err != nil {
		t.Fatalf("OpenDir of a missing folder: %v", err)
	}
	b, _ := Builtin()
	if got, want := len(l.Registry().NodeTypes())+len(l.Registry().LinkTypes()), len(b.NodeTypes())+len(b.LinkTypes()); got != want {
		t.Errorf("got %d types, want the %d built-in ones", got, want)
	}
	events := watch(t, l)
	writeAtomic(t, filepath.Join(dir, "x.yaml"), typeFile("x", "node"))
	wantReload(t, events, Change{Added: []string{"x"}})
}

func TestLoadDirRejectsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "types")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(path); err == nil {
		t.Error("LoadDir accepted a file as type folder")
	}
}

func TestWithBuiltinsNamesEveryClash(t *testing.T) {
	_, err := WithBuiltins(mapFS(map[string]string{
		"a.yaml":   typeFile("router", "node"),
		"b/c.yaml": typeFile("bgp-session", "link"),
		"ok.yaml":  typeFile("own", "node"),
	}))
	wantErr(t, err, ErrBuiltinType, `a.yaml: type "router"`, `b/c.yaml: type "bgp-session"`)
}
