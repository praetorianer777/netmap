package types

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

const sdwan = `
types:
  - name: sdwan-edge
    kind: node
    layer: overlay
    attributes:
      - name: serial
        description: Serial number of the appliance
      - name: hostname
        description: Host name configured on the appliance
      - name: site
        description: Site the appliance serves
    identity: [serial]
  - name: sdwan-tunnel
    kind: link
    layer: overlay
    attributes:
      - name: tunnel-id
        description: Tunnel identifier assigned by the controller
      - name: transport
        description: Underlay transport, such as mpls or internet
    identity: [tunnel-id]
`

func TestTypeFromDefinitionFile(t *testing.T) {
	req.Verifies(t, "NETMAP-R17")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sdwan.yaml"), []byte(sdwan), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Load(os.DirFS(dir))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	wantEdge := Type{
		Name:  "sdwan-edge",
		Kind:  Node,
		Layer: graph.Overlay,
		Attributes: []Attribute{
			{Name: "serial", Description: "Serial number of the appliance", Type: String, Required: true},
			{Name: "hostname", Description: "Host name configured on the appliance", Type: String},
			{Name: "site", Description: "Site the appliance serves", Type: String},
		},
		Identity: [][]string{{"serial"}},
	}
	wantTunnel := Type{
		Name:  "sdwan-tunnel",
		Kind:  Link,
		Layer: graph.Overlay,
		Attributes: []Attribute{
			{Name: "tunnel-id", Description: "Tunnel identifier assigned by the controller", Type: String, Required: true},
			{Name: "transport", Description: "Underlay transport, such as mpls or internet", Type: String},
		},
		Identity: [][]string{{"tunnel-id"}},
	}

	if got, ok := r.NodeType("sdwan-edge"); !ok || !reflect.DeepEqual(got, wantEdge) {
		t.Errorf("NodeType(sdwan-edge) = %+v, %v; want %+v", got, ok, wantEdge)
	}
	if got, ok := r.LinkType("sdwan-tunnel"); !ok || !reflect.DeepEqual(got, wantTunnel) {
		t.Errorf("LinkType(sdwan-tunnel) = %+v, %v; want %+v", got, ok, wantTunnel)
	}
	if _, ok := r.LinkType("sdwan-edge"); ok {
		t.Error("node type sdwan-edge is also listed as a link type")
	}
	if _, ok := r.NodeType("sdwan-tunnel"); ok {
		t.Error("link type sdwan-tunnel is also listed as a node type")
	}
	if got := r.NodeTypes(); !reflect.DeepEqual(got, []Type{wantEdge}) {
		t.Errorf("NodeTypes() = %+v", got)
	}
	if got := r.LinkTypes(); !reflect.DeepEqual(got, []Type{wantTunnel}) {
		t.Errorf("LinkTypes() = %+v", got)
	}
}

func TestTypesFromSeveralFilesInStableOrder(t *testing.T) {
	fsys := fstest.MapFS{
		"b.yml": {Data: []byte(`
types:
  - {name: roadm-degree, kind: node, layer: optical, attributes: [{name: id}], identity: [id]}
---
types:
  - {name: cloud-tgw, kind: node, layer: cloud, attributes: [{name: id}], identity: [id]}
`)},
		"a.yaml":     {Data: []byte("types:\n  - {name: aws-vpc, kind: node, layer: cloud, attributes: [{name: id}], identity: [id]}\n")},
		"notes.txt":  {Data: []byte("not a definition")},
		"empty.yaml": {Data: nil},
	}
	r, err := Load(fsys)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var names []string
	for _, ty := range r.NodeTypes() {
		names = append(names, ty.Name)
	}
	if want := []string{"aws-vpc", "cloud-tgw", "roadm-degree"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("NodeTypes names = %v, want %v", names, want)
	}
	if len(r.LinkTypes()) != 0 {
		t.Fatalf("LinkTypes = %v, want none", r.LinkTypes())
	}
}

func TestReturnedTypesAreCopies(t *testing.T) {
	r, err := Load(fstest.MapFS{"t.yaml": {Data: []byte(sdwan)}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.NodeType("sdwan-edge")
	got.Attributes[0].Name = "changed"
	got.Identity[0][0] = "changed"
	again, _ := r.NodeType("sdwan-edge")
	if again.Attributes[0].Name != "serial" || again.Identity[0][0] != "serial" {
		t.Fatalf("registry changed through a returned type: %+v", again)
	}
}

func loadErr(t *testing.T, files map[string]string) error {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, data := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(data)}
	}
	r, err := Load(fsys)
	if err == nil {
		t.Fatal("Load accepted an invalid definition")
	}
	if r != nil {
		t.Fatal("Load returned a registry along with an error")
	}
	return err
}

func wantErr(t *testing.T, err, target error, mentions ...string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got %v, want %v", err, target)
	}
	for _, m := range mentions {
		if !strings.Contains(err.Error(), m) {
			t.Errorf("error %q does not mention %q", err, m)
		}
	}
}

func TestMissingTypeName(t *testing.T) {
	err := loadErr(t, map[string]string{"x.yaml": `
types:
  - {name: ok, kind: node, layer: l2, attributes: [{name: id}], identity: [id]}
  - {kind: node, layer: l2}
`})
	wantErr(t, err, ErrMissingName, "x.yaml", "type #2")
}

func TestMissingAttributeName(t *testing.T) {
	err := loadErr(t, map[string]string{"x.yaml": `
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{description: no name}]
`})
	wantErr(t, err, ErrMissingName, "x.yaml", `"sw"`, "attribute #1")
}

func TestUnknownKind(t *testing.T) {
	for _, kind := range []string{"", "Node", "edge"} {
		err := loadErr(t, map[string]string{"x.yaml": "types:\n  - {name: sw, kind: '" + kind + "', layer: l2}\n"})
		wantErr(t, err, ErrUnknownKind, "x.yaml", `"sw"`)
	}
}

func TestInvalidLayer(t *testing.T) {
	for _, layer := range []string{"", "l7", "Overlay"} {
		err := loadErr(t, map[string]string{"x.yaml": "types:\n  - {name: sw, kind: node, layer: '" + layer + "'}\n"})
		wantErr(t, err, graph.ErrInvalidLayer, "x.yaml", `"sw"`)
	}
}

func TestIdentityKeyNotAnAttribute(t *testing.T) {
	err := loadErr(t, map[string]string{"x.yaml": `
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{name: hostname}]
    identity: [serial]
`})
	wantErr(t, err, ErrUnknownIdentityKey, "x.yaml", `"sw"`, `"serial"`)
}

func TestDuplicateAttribute(t *testing.T) {
	err := loadErr(t, map[string]string{"x.yaml": `
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{name: serial}, {name: serial}]
`})
	wantErr(t, err, ErrDuplicateAttribute, "x.yaml", `"sw"`, `"serial"`)
}

func TestDuplicateType(t *testing.T) {
	t.Run("in one file", func(t *testing.T) {
		err := loadErr(t, map[string]string{"x.yaml": `
types:
  - {name: sw, kind: node, layer: l2, attributes: [{name: id}], identity: [id]}
  - {name: sw, kind: node, layer: l3, attributes: [{name: id}], identity: [id]}
`})
		wantErr(t, err, ErrDuplicateType, "x.yaml", `"sw"`)
	})
	t.Run("across files", func(t *testing.T) {
		err := loadErr(t, map[string]string{
			"a.yaml": "types:\n  - {name: sw, kind: node, layer: l2, attributes: [{name: id}], identity: [id]}\n",
			"b.yaml": "types:\n  - {name: sw, kind: node, layer: l2, attributes: [{name: id}], identity: [id]}\n",
		})
		wantErr(t, err, ErrDuplicateType, "a.yaml", "b.yaml", `"sw"`)
	})
	t.Run("as node and link", func(t *testing.T) {
		err := loadErr(t, map[string]string{"x.yaml": `
types:
  - {name: sw, kind: node, layer: l2, attributes: [{name: id}], identity: [id]}
  - {name: sw, kind: link, layer: l2, attributes: [{name: id}], identity: [id]}
`})
		wantErr(t, err, ErrDuplicateType, "x.yaml", `"sw"`)
	})
}

func TestUnknownFieldRejected(t *testing.T) {
	err := loadErr(t, map[string]string{"x.yaml": `
types:
  - {name: sw, kind: node, layer: l2, colour: blue}
`})
	if !strings.Contains(err.Error(), "x.yaml") || !strings.Contains(err.Error(), "colour") {
		t.Fatalf("error %q should name the file and the unknown field", err)
	}
}
