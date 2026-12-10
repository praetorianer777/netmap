package types

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/req"
)

const validRouter = `
types:
  - name: router
    kind: node
    layer: l3
    attributes:
      - name: hostname
    identity: [hostname]
`

const validFiber = `
types:
  - name: fiber
    kind: link
    layer: optical
    attributes:
      - name: circuit-id
    identity: [circuit-id]
`

func TestInvalidFileStopsLoad(t *testing.T) {
	req.Verifies(t, "NETMAP-R54")

	valid := fstest.MapFS{
		"m-router.yaml": {Data: []byte(validRouter)},
		"n-fiber.yml":   {Data: []byte(validFiber)},
	}
	if r, err := Load(valid); err != nil || len(r.NodeTypes()) != 1 || len(r.LinkTypes()) != 1 {
		t.Fatalf("valid fixtures alone: Load = %v, %v; want one node and one link type", r, err)
	}

	invalid := map[string]string{
		"yaml syntax error": "types:\n  - name: broken\n    kind: [node\n",
		"unknown field": `
types:
  - name: switch
    kind: node
    layer: l2
    colour: blue
    attributes:
      - name: serial
    identity: [serial]
`,
		"unknown kind": `
types:
  - name: switch
    kind: gadget
    layer: l2
    attributes:
      - name: serial
    identity: [serial]
`,
	}
	positions := map[string]string{
		"first": "a-invalid.yaml",
		"last":  "z-invalid.yaml",
	}

	for kind, body := range invalid {
		for pos, path := range positions {
			t.Run(kind+"/"+pos, func(t *testing.T) {
				fsys := fstest.MapFS{path: {Data: []byte(body)}}
				for name, f := range valid {
					fsys[name] = f
				}
				r, err := Load(fsys)
				if err == nil {
					t.Fatal("Load returned no error")
				}
				if r != nil {
					t.Errorf("Load returned registry with %d node and %d link types; want nil",
						len(r.NodeTypes()), len(r.LinkTypes()))
				}
				if !strings.Contains(err.Error(), path) {
					t.Errorf("error %q does not name %s", err, path)
				}
			})
		}
	}
}
