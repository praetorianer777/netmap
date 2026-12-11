package importer_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const reloadBoxTypes = `
types:
  - name: lab-box
    kind: node
    layer: physical
    identity: [serial]
    attributes:
      - {name: serial}
      - {name: hostname}
      - {name: site}
`

const reloadSource = "importer:iproute2"

// writeTypes replaces the file name in dir in one rename, so that a
// running Watch never reads it half written.
func writeTypes(t *testing.T, dir, name, data string) {
	t.Helper()
	tmp := filepath.Join(dir, "."+name+".tmp")
	if err := os.WriteFile(tmp, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// reloadingTypes opens a type folder holding reloadBoxTypes and watches
// it. Each value received from the returned channel is one reload.
func reloadingTypes(t *testing.T) (string, *types.Live, <-chan types.Change) {
	t.Helper()
	dir := t.TempDir()
	writeTypes(t, dir, "lab.yaml", reloadBoxTypes)
	live, err := types.OpenDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	reloads := make(chan types.Change, 4)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		live.Watch(ctx, types.WatchOptions{
			Interval: 20 * time.Millisecond,
			OnReload: func(c types.Change) { reloads <- c },
			OnError:  func(err error) { t.Errorf("reload: %v", err) },
		})
	}()
	t.Cleanup(func() { cancel(); <-done })
	return dir, live, reloads
}

func waitReload(t *testing.T, reloads <-chan types.Change) {
	t.Helper()
	select {
	case c := <-reloads:
		if c.Empty() {
			t.Fatal("reload changed no type")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("types were not reloaded")
	}
}

func reloadState(g *graph.Graph) string {
	var b strings.Builder
	for _, n := range g.Nodes() {
		fmt.Fprintf(&b, "node %+v\n", n)
		for _, name := range []string{"serial", "hostname", "site"} {
			for _, s := range []graph.State{graph.Intended, graph.Observed} {
				if v, ok := g.Attr(n.ID, s, name); ok {
					fmt.Fprintf(&b, "attr %s %s %s %+v\n", n.ID, s, name, v)
				}
			}
		}
	}
	return b.String()
}

func reloadFragment() importer.Fragment {
	val := func(name, value string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Intended, Value: value, Source: reloadSource}
	}
	return importer.Fragment{Nodes: []importer.NodeEntry{
		{Node: graph.Node{ID: "f-box", Type: "lab-box", Layer: graph.Physical}, Attrs: []graph.AttrValue{
			val("serial", "S1"), val("hostname", "core2"), val("site", "ber1"),
		}},
	}}
}

func TestTypeReloadOutdatesPendingImport(t *testing.T) {
	req.Verifies(t, "NETMAP-R92")

	setup := func(t *testing.T) (string, *graph.Graph, *merge.Pending, <-chan types.Change) {
		t.Helper()
		dir, live, reloads := reloadingTypes(t)
		g := graph.New(live)
		if err := g.AddNode(graph.Node{ID: "box1", Type: "lab-box", Layer: graph.Physical},
			graph.AttrValue{Name: "serial", State: graph.Intended, Value: "S1", Source: "person:alice"},
			graph.AttrValue{Name: "hostname", State: graph.Intended, Value: "core1", Source: "person:alice"}); err != nil {
			t.Fatal(err)
		}
		return dir, g, merge.NewLivePending(g, live), reloads
	}

	outdating := []struct {
		name string
		file string
		// restages says whether the import can be staged again after the
		// reload; an import using an attribute the reload removed cannot.
		restages bool
	}{
		{"an attribute the import sets is no longer defined", `
types:
  - name: lab-box
    kind: node
    layer: physical
    identity: [serial]
    attributes:
      - {name: serial}
      - {name: hostname}
`, false},
		{"a new identity makes the import add an element instead of changing one", `
types:
  - name: lab-box
    kind: node
    layer: physical
    identity: [hostname]
    attributes:
      - {name: serial}
      - {name: hostname}
      - {name: site}
`, true},
	}
	for _, tc := range outdating {
		t.Run(tc.name, func(t *testing.T) {
			dir, g, p, reloads := setup(t)
			shown, err := p.Stage(reloadFragment(), reloadSource)
			if err != nil {
				t.Fatal(err)
			}
			writeTypes(t, dir, "lab.yaml", tc.file)
			waitReload(t, reloads)
			before := reloadState(g)

			if err := p.Confirm(shown.ID); !errors.Is(err, merge.ErrPreviewOutdated) {
				t.Fatalf("Confirm: err = %v; want ErrPreviewOutdated", err)
			}
			if after := reloadState(g); after != before {
				t.Fatalf("refused confirmation changed the graph:\nbefore:\n%s\nafter:\n%s", before, after)
			}
			if _, err := p.Get(shown.ID); !errors.Is(err, merge.ErrUnknownImport) {
				t.Errorf("Get after the refusal: err = %v; want ErrUnknownImport", err)
			}

			fresh, err := p.Stage(reloadFragment(), reloadSource)
			if !tc.restages {
				if err == nil {
					t.Fatalf("staging again = %+v; want an error", fresh)
				}
				return
			}
			if err != nil {
				t.Fatalf("staging a fresh preview: %v", err)
			}
			if err := p.Confirm(fresh.ID); err != nil {
				t.Fatalf("Confirm of the fresh preview: %v", err)
			}
		})
	}

	keeping := []struct {
		name, file, content string
	}{
		{"another type is added", "other.yaml", `
types:
  - name: lab-shelf
    kind: node
    layer: optical
    identity: [shelf-id]
    attributes:
      - {name: shelf-id}
`},
		{"the import's type gains an attribute the import does not use", "lab.yaml", reloadBoxTypes + "      - {name: rack}\n"},
	}
	for _, tc := range keeping {
		t.Run(tc.name, func(t *testing.T) {
			dir, g, p, reloads := setup(t)
			shown, err := p.Stage(reloadFragment(), reloadSource)
			if err != nil {
				t.Fatal(err)
			}
			writeTypes(t, dir, tc.file, tc.content)
			waitReload(t, reloads)

			if err := p.Confirm(shown.ID); err != nil {
				t.Fatalf("Confirm after a reload that leaves the preview alone: %v", err)
			}
			if v, ok := g.Attr("box1", graph.Intended, "hostname"); !ok || v.Value != "core2" {
				t.Errorf("hostname of box1 = %+v, %v; want core2", v, ok)
			}
		})
	}
}
