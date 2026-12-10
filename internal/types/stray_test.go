package types

import (
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestStrayFileReported(t *testing.T) {
	req.Verifies(t, "NETMAP-R53")

	t.Run("stray files at all depths are reported and do not stop the load", func(t *testing.T) {
		r, err := Load(mapFS(map[string]string{
			"router.yaml":              typeFile("router", "node"),
			"README.md":                "# types\n",
			"switch.YAML":              typeFile("switch", "node"),
			"optical/fibre.yml":        typeFile("fibre", "link"),
			"optical/fibre.yaml.bak":   typeFile("fibre", "link"),
			"cloud/aws/vpc.yaml":       typeFile("vpc", "node"),
			"cloud/aws/subnet.txt":     typeFile("subnet", "node"),
			"a.txt":                    "",
			"a/b.yaml":                 typeFile("b", "node"),
			"a/c.json":                 "{}",
			"sd-wan/.draft.md":         "hidden",
			".notes.txt":               "hidden",
			".git/config":              "hidden",
			"optical/.cache/fibre.bak": "hidden",
		}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		want := []string{
			"README.md",
			"a.txt",
			"a/c.json",
			"cloud/aws/subnet.txt",
			"optical/fibre.yaml.bak",
			"switch.YAML",
		}
		if got := r.Stray(); !slices.Equal(got, want) {
			t.Errorf("Stray() = %q; want %q", got, want)
		}
		for _, n := range []string{"router", "vpc", "b"} {
			if _, ok := r.NodeType(n); !ok {
				t.Errorf("node type %q not loaded", n)
			}
		}
		if _, ok := r.LinkType("fibre"); !ok {
			t.Error(`link type "fibre" not loaded`)
		}
		for _, n := range []string{"switch", "subnet"} {
			if _, ok := r.NodeType(n); ok {
				t.Errorf("node type %q loaded from a stray file", n)
			}
		}
	})

	t.Run("no stray files gives an empty list", func(t *testing.T) {
		r, err := Load(mapFS(map[string]string{
			"router.yaml":       typeFile("router", "node"),
			"optical/fibre.yml": typeFile("fibre", "link"),
			".hidden.txt":       "hidden",
		}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := r.Stray(); len(got) != 0 {
			t.Errorf("Stray() = %q; want none", got)
		}
	})

	t.Run("directories are not reported", func(t *testing.T) {
		r, err := Load(fstest.MapFS{
			"router.yaml": {Data: []byte(typeFile("router", "node"))},
			"empty":       {Mode: fs.ModeDir},
		})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := r.Stray(); len(got) != 0 {
			t.Errorf("Stray() = %q; want none", got)
		}
	})

	t.Run("caller cannot change the list", func(t *testing.T) {
		r, err := Load(mapFS(map[string]string{"README.md": ""}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		r.Stray()[0] = "changed"
		if got := r.Stray()[0]; got != "README.md" {
			t.Errorf("Stray()[0] = %q after change to a copy; want README.md", got)
		}
	})
}
