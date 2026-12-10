package types

import (
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/req"
)

const (
	nodeRouter = `
  - name: router
    kind: node
    layer: l3
    attributes: [{name: hostname}]
    identity: [hostname]
`
	linkRouter = `
  - name: router
    kind: link
    layer: l3
    attributes: [{name: circuit-id}]
    identity: [circuit-id]
`
	linkUplink = `
  - name: uplink
    kind: link
    layer: l3
    attributes: [{name: circuit-id}]
    identity: [circuit-id]
`
)

func TestOneTypeNamespace(t *testing.T) {
	req.Verifies(t, "NETMAP-R55")

	t.Run("node and link in one file", func(t *testing.T) {
		err := loadErr(t, map[string]string{"x.yaml": "types:" + nodeRouter + linkRouter})
		wantErr(t, err, ErrDuplicateType, "x.yaml", `"router"`)
	})
	t.Run("node and link in two files", func(t *testing.T) {
		err := loadErr(t, map[string]string{
			"a.yaml": "types:" + nodeRouter,
			"b.yaml": "types:" + linkRouter,
		})
		wantErr(t, err, ErrDuplicateType, "a.yaml", "b.yaml", `"router"`)
	})
	t.Run("link before node in two files", func(t *testing.T) {
		err := loadErr(t, map[string]string{
			"a.yaml": "types:" + linkRouter,
			"b.yaml": "types:" + nodeRouter,
		})
		wantErr(t, err, ErrDuplicateType, "a.yaml", "b.yaml", `"router"`)
	})
	t.Run("node and link in two documents of one file", func(t *testing.T) {
		err := loadErr(t, map[string]string{"x.yaml": "types:" + nodeRouter + "---\ntypes:" + linkRouter})
		wantErr(t, err, ErrDuplicateType, "x.yaml", `"router"`)
	})
	t.Run("distinct names load", func(t *testing.T) {
		r, err := Load(fstest.MapFS{
			"x.yaml": &fstest.MapFile{Data: []byte("types:" + nodeRouter + linkUplink)},
		})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got, ok := r.NodeType("router"); !ok || got.Kind != Node {
			t.Errorf("NodeType(router) = %+v, %v; want a node type", got, ok)
		}
		if got, ok := r.LinkType("uplink"); !ok || got.Kind != Link {
			t.Errorf("LinkType(uplink) = %+v, %v; want a link type", got, ok)
		}
		if _, ok := r.LinkType("router"); ok {
			t.Error("LinkType(router) found a node type")
		}
		if _, ok := r.NodeType("uplink"); ok {
			t.Error("NodeType(uplink) found a link type")
		}
	})
}
