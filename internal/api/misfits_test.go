package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

const labTypes = `types:
  - name: lab-box
    kind: node
    layer: physical
    attributes: [{name: serial}, {name: note}]
    identity: [serial]
  - name: lab-vm
    kind: node
    layer: cloud
    attributes: [{name: name}]
    identity: [name]
  - name: lab-cable
    kind: link
    layer: physical
    attributes: [{name: length}]
    identity: [length]
`

// changedLabTypes removes lab-vm and lab-cable, moves lab-box to l2 with a
// new required attribute site and no attribute note, and adds the types
// the misfits can be given instead.
const changedLabTypes = `types:
  - name: lab-box
    kind: node
    layer: l2
    attributes: [{name: serial}, {name: site}]
    identity: [serial, site]
  - name: lab-device
    kind: node
    layer: physical
    attributes: [{name: serial}, {name: note}]
    identity: [serial]
  - name: lab-instance
    kind: node
    layer: cloud
    attributes: [{name: name}]
    identity: [name]
  - name: lab-fibre
    kind: link
    layer: physical
    attributes: [{name: length}]
    identity: [length]
`

func writeTypes(t *testing.T, dir, data string) {
	t.Helper()
	tmp := filepath.Join(dir, ".lab.yaml.tmp")
	if err := os.WriteFile(tmp, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, "lab.yaml")); err != nil {
		t.Fatal(err)
	}
}

func addLabElements(t *testing.T, g *graph.Graph) {
	t.Helper()
	val := func(name, v string) graph.AttrValue {
		return graph.AttrValue{Name: name, State: graph.Observed, Value: v, Source: "test"}
	}
	for _, err := range []error{
		g.AddNode(graph.Node{ID: "box1", Type: "lab-box", Layer: graph.Physical}, val("serial", "1"), val("note", "spare")),
		g.AddNode(graph.Node{ID: "box2", Type: "lab-box", Layer: graph.Physical}, val("serial", "2")),
		g.AddNode(graph.Node{ID: "vm1", Type: "lab-vm", Layer: graph.Cloud}, val("name", "vm1")),
		g.AddLink(graph.Link{ID: "cable1", Type: "lab-cable", Layer: graph.Physical, A: "box1", B: "box2"}, val("length", "3")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

var wantLabMisfits = []misfitJSON{
	{graph.SubjectNode, "box1", "lab-box", graph.Physical, []problemJSON{
		{Kind: graph.ProblemLayerMismatch, TypeLayer: graph.L2},
		{Kind: graph.ProblemMissingRequired, Attribute: "site"},
		{Kind: graph.ProblemUndeclaredAttribute, Attribute: "note"},
	}},
	{graph.SubjectNode, "box2", "lab-box", graph.Physical, []problemJSON{
		{Kind: graph.ProblemLayerMismatch, TypeLayer: graph.L2},
		{Kind: graph.ProblemMissingRequired, Attribute: "site"},
	}},
	{graph.SubjectNode, "vm1", "lab-vm", graph.Cloud, []problemJSON{{Kind: graph.ProblemUndefinedType}}},
	{graph.SubjectLink, "cable1", "lab-cable", graph.Physical, []problemJSON{{Kind: graph.ProblemUndefinedType}}},
}

func TestMisfitElementsListedAndFixable(t *testing.T) {
	req.Verifies(t, "NETMAP-R134")

	t.Run("listed at start", func(t *testing.T) {
		dir := t.TempDir()
		writeTypes(t, dir, labTypes)
		before, err := types.OpenDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var history []graph.Record
		g := graph.New(before)
		g.OnCommit(func(r graph.Record) { history = append(history, r) })
		addLabElements(t, g)

		writeTypes(t, dir, changedLabTypes)
		live, err := types.OpenDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		restarted := graph.New(live)
		for _, r := range history {
			if err := restarted.Replay(r); err != nil {
				t.Fatal(err)
			}
		}
		c := client{t: t, s: NewForGraph(restarted, live, importer.Default(), nil), doc: openAPIDoc(t)}
		var got misfitsJSON
		c.do(http.MethodGet, "/misfits", "", http.StatusOK, &got)
		if !jsonEqual(t, got.Misfits, wantLabMisfits) {
			t.Errorf("GET misfits after a restart =\n%+v\nwant\n%+v", got.Misfits, wantLabMisfits)
		}
	})

	t.Run("listed after a reload, and fixed by other types or removal", func(t *testing.T) {
		dir := t.TempDir()
		writeTypes(t, dir, labTypes)
		live, err := types.OpenDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		s := New(live, importer.Default())
		c := client{t: t, s: s, doc: openAPIDoc(t)}
		addLabElements(t, s.g)
		var got misfitsJSON
		c.do(http.MethodGet, "/misfits", "", http.StatusOK, &got)
		if got.Misfits == nil || len(got.Misfits) != 0 {
			t.Fatalf("GET misfits before the reload = %+v, want an empty list", got)
		}

		reloaded := make(chan struct{}, 1)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			live.Watch(ctx, types.WatchOptions{
				Interval: 10 * time.Millisecond,
				OnReload: func(types.Change) { reloaded <- struct{}{} },
				OnError:  func(err error) { t.Errorf("reload: %v", err) },
			})
		}()
		t.Cleanup(func() { cancel(); <-done })
		writeTypes(t, dir, changedLabTypes)
		select {
		case <-reloaded:
		case <-time.After(5 * time.Second):
			t.Fatal("no reload within 5s")
		}

		c.do(http.MethodGet, "/misfits", "", http.StatusOK, &got)
		if !jsonEqual(t, got.Misfits, wantLabMisfits) {
			t.Fatalf("GET misfits after a reload =\n%+v\nwant\n%+v", got.Misfits, wantLabMisfits)
		}

		c.do(http.MethodPut, "/nodes/vm1/type", `{"type": "lab-gone"}`, http.StatusUnprocessableEntity, nil)
		c.do(http.MethodPut, "/nodes/vm1/type", `{"type": "lab-device"}`, http.StatusUnprocessableEntity, nil)
		c.do(http.MethodPut, "/nodes/cable1/type", `{"type": "lab-fibre"}`, http.StatusNotFound, nil)
		c.do(http.MethodPut, "/nodes/vm1/type", `{}`, http.StatusBadRequest, nil)

		var n nodeJSON
		c.do(http.MethodPut, "/nodes/vm1/type", `{"type": "lab-instance"}`, http.StatusOK, &n)
		if n.ID != "vm1" || n.Type != "lab-instance" || len(n.Attrs) != 1 {
			t.Errorf("PUT nodes/vm1/type = %+v, want vm1 of type lab-instance with its value", n)
		}
		var l linkJSON
		c.do(http.MethodPut, "/links/cable1/type", `{"type": "lab-fibre"}`, http.StatusOK, &l)
		if l.Type != "lab-fibre" || l.A != "box1" || l.B != "box2" {
			t.Errorf("PUT links/cable1/type = %+v, want cable1 of type lab-fibre between box1 and box2", l)
		}
		c.do(http.MethodPut, "/nodes/box1/type", `{"type": "lab-device"}`, http.StatusOK, &n)

		s.mu.Lock()
		err = s.g.RemoveNode("box2", "")
		s.mu.Unlock()
		if err == nil {
			t.Error("box2 was removed while cable1 ends at it")
		}
		s.mu.Lock()
		err = s.g.RemoveLink("cable1", "")
		if err == nil {
			err = s.g.RemoveNode("box2", "")
		}
		s.mu.Unlock()
		if err != nil {
			t.Fatalf("remove the misfit box2: %v", err)
		}

		c.do(http.MethodGet, "/misfits", "", http.StatusOK, &got)
		if len(got.Misfits) != 0 {
			t.Errorf("GET misfits after the fixes = %+v, want none", got.Misfits)
		}
		var ch changesJSON
		c.do(http.MethodGet, "/changes?from=2000-01-01T00:00:00Z&to=2999-01-01T00:00:00Z", "", http.StatusOK, &ch)
		var retyped []string
		for _, x := range ch.Changes {
			if x.Subject == graph.SubjectType {
				retyped = append(retyped, string(x.ID)+":"+x.Old+"->"+x.New+" by "+x.Source)
			}
		}
		want := []string{
			"vm1:lab-vm->lab-instance by " + LocalUser,
			"cable1:lab-cable->lab-fibre by " + LocalUser,
			"box1:lab-box->lab-device by " + LocalUser,
		}
		if !jsonEqual(t, retyped, want) {
			t.Errorf("type changes = %q, want %q", retyped, want)
		}
	})
}
