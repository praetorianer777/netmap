package types

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/req"
)

func typeFile(name, kind string) string {
	return "types:\n  - {name: " + name + ", kind: " + kind +
		", layer: l3, attributes: [{name: id}], identity: [id]}\n"
}

func mapFS(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, data := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(data)}
	}
	return fsys
}

func TestTypesFromSubfolders(t *testing.T) {
	req.Verifies(t, "NETMAP-R52")

	t.Run("all depths load", func(t *testing.T) {
		r, err := Load(mapFS(map[string]string{
			"router.yaml":             typeFile("router", "node"),
			"optical/fibre.yaml":      typeFile("fibre", "link"),
			"cloud/aws/vpc.yml":       typeFile("vpc", "node"),
			"sd-wan/edge/tunnel.yaml": typeFile("tunnel", "link"),
		}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		for _, n := range []string{"router", "vpc"} {
			if _, ok := r.NodeType(n); !ok {
				t.Errorf("node type %q not loaded", n)
			}
		}
		for _, n := range []string{"fibre", "tunnel"} {
			if _, ok := r.LinkType(n); !ok {
				t.Errorf("link type %q not loaded", n)
			}
		}
	})

	t.Run("invalid file in subfolder stops load", func(t *testing.T) {
		for _, path := range []string{"optical/broken.yaml", "cloud/aws/broken.yaml"} {
			t.Run(path, func(t *testing.T) {
				err := loadErr(t, map[string]string{
					"router.yaml":      typeFile("router", "node"),
					"optical/a.yaml":   typeFile("fibre", "link"),
					"cloud/aws/z.yaml": typeFile("vpc", "node"),
					path:               typeFile("gadget", "gizmo"),
				})
				wantErr(t, err, ErrUnknownKind, path)
			})
		}
	})

	t.Run("syntax error in subfolder names its path", func(t *testing.T) {
		err := loadErr(t, map[string]string{
			"router.yaml":       typeFile("router", "node"),
			"optical/bad.yaml":  "types:\n  - name: broken\n    kind: [node\n",
			"optical/good.yaml": typeFile("fibre", "link"),
		})
		if !strings.Contains(err.Error(), "optical/bad.yaml") {
			t.Errorf("error %q does not name optical/bad.yaml", err)
		}
	})

	t.Run("duplicate across folders names both paths", func(t *testing.T) {
		err := loadErr(t, map[string]string{
			"optical/router.yaml":   typeFile("router", "node"),
			"cloud/aws/router.yaml": typeFile("router", "link"),
			"sd-wan/unrelated.yaml": typeFile("edge", "node"),
		})
		wantErr(t, err, ErrDuplicateType, "optical/router.yaml", "cloud/aws/router.yaml", `"router"`)
	})

	t.Run("hidden folders and files are skipped", func(t *testing.T) {
		r, err := Load(mapFS(map[string]string{
			"router.yaml":           typeFile("router", "node"),
			".git/config.yaml":      "not: [valid",
			"optical/.draft/x.yaml": typeFile("router", "node"),
			"optical/.fibre.yaml":   typeFile("router", "link"),
			".hidden.yml":           typeFile("ghost", "node"),
			"optical/fibre.yaml":    typeFile("fibre", "link"),
		}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := len(r.NodeTypes()) + len(r.LinkTypes()); got != 2 {
			t.Errorf("loaded %d types; want router and fibre only", got)
		}
		if _, ok := r.NodeType("ghost"); ok {
			t.Error("hidden file .hidden.yml was loaded")
		}
	})
}
