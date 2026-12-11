package types

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestTypeLoadIgnoresHiddenEntries(t *testing.T) {
	req.Verifies(t, "NETMAP-R71")

	t.Run("hidden files and folders at any depth are not read", func(t *testing.T) {
		r, err := Load(mapFS(map[string]string{
			"router.yaml":                   typeFile("router", "node"),
			"optical/fibre.yaml":            typeFile("fibre", "link"),
			".git/config":                   "[core]\n",
			".git/objects/ab/types.yaml":    "not: [valid",
			".swp.yaml":                     "not: [valid",
			".ghost.yml":                    typeFile("ghost", "node"),
			".router.yaml":                  typeFile("router", "node"),
			"optical/.fibre.yaml.swp":       "binary junk",
			"optical/.backup/fibre.yaml":    typeFile("fibre", "link"),
			"optical/.backup/shadow.yaml":   typeFile("shadow", "link"),
			"optical/deep/.hidden/x.yml":    typeFile("x", "node"),
			"optical/deep/.notes":           "notes",
			"cloud/.DS_Store":               "",
			"cloud/vpc.yaml":                typeFile("vpc", "node"),
			"cloud/.terraform/plan.yaml":    typeFile("plan", "node"),
			"cloud/.terraform/README.md":    "# not a stray file",
			"optical/deep/.hidden/data.txt": "not a stray file",
		}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := len(r.NodeTypes()) + len(r.LinkTypes()); got != 3 {
			t.Errorf("loaded %d types; want router, fibre and vpc only", got)
		}
		for _, n := range []string{"ghost", "shadow", "x", "plan"} {
			if _, ok := r.NodeType(n); ok {
				t.Errorf("type %q from a hidden entry was loaded", n)
			}
			if _, ok := r.LinkType(n); ok {
				t.Errorf("type %q from a hidden entry was loaded", n)
			}
		}
		if got := r.Stray(); len(got) != 0 {
			t.Errorf("Stray() = %q; hidden entries must not be listed", got)
		}
	})

	t.Run("a type folder under version control loads from disk", func(t *testing.T) {
		dir := t.TempDir()
		files := map[string]string{
			"wan/edge.yaml":         typeFile("lab-box", "node"),
			".git/HEAD":             "ref: refs/heads/main\n",
			".git/info/types.yaml":  "not: [valid",
			"wan/.edge.yaml.swp":    "junk",
			"wan/.edge.yaml~":       "junk",
			".vscode/settings.yaml": typeFile("lab-box", "node"),
		}
		for name, data := range files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r, err := LoadDir(dir)
		if err != nil {
			t.Fatalf("LoadDir: %v", err)
		}
		if _, ok := r.NodeType("lab-box"); !ok {
			t.Error(`node type "lab-box" not loaded`)
		}
		if got := r.Stray(); len(got) != 0 {
			t.Errorf("Stray() = %q; hidden entries must not be listed", got)
		}
	})
}
