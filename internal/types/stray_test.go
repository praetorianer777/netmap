package types

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/req"
)

var strayFiles = map[string]string{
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
}

var wantStray = []string{
	"README.md",
	"a.txt",
	"a/c.json",
	"cloud/aws/subnet.txt",
	"optical/fibre.yaml.bak",
	"switch.YAML",
}

func strayPaths(err error) []string {
	var out []string
	for _, line := range strings.Split(err.Error(), "\n") {
		if path, ok := strings.CutSuffix(line, ": "+ErrStrayFile.Error()); ok {
			out = append(out, path)
		}
	}
	return out
}

func TestStrayFileReported(t *testing.T) {
	req.Verifies(t, "NETMAP-R53")

	t.Run("stray files at all depths are named by path", func(t *testing.T) {
		_, err := Load(mapFS(strayFiles))
		if !errors.Is(err, ErrStrayFile) {
			t.Fatalf("Load error = %v; want it to wrap ErrStrayFile", err)
		}
		if got := strayPaths(err); strings.Join(got, ",") != strings.Join(wantStray, ",") {
			t.Errorf("stray files named = %q; want %q", got, wantStray)
		}
	})

	t.Run("no stray files gives no error", func(t *testing.T) {
		_, err := Load(mapFS(map[string]string{
			"router.yaml":       typeFile("router", "node"),
			"optical/fibre.yml": typeFile("fibre", "link"),
			".hidden.txt":       "hidden",
		}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
	})

	t.Run("directories are not reported", func(t *testing.T) {
		_, err := Load(fstest.MapFS{
			"router.yaml": {Data: []byte(typeFile("router", "node"))},
			"empty":       {Mode: fs.ModeDir},
		})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
	})
}

func TestStrayFileStopsTypeLoad(t *testing.T) {
	req.Verifies(t, "NETMAP-R115")

	t.Run("no type is loaded and every stray file is named", func(t *testing.T) {
		r, err := Load(mapFS(strayFiles))
		if r != nil {
			t.Errorf("Load returned a registry with %d node and %d link types; want none",
				len(r.NodeTypes()), len(r.LinkTypes()))
		}
		if err == nil {
			t.Fatal("Load returned no error")
		}
		if got := strayPaths(err); strings.Join(got, ",") != strings.Join(wantStray, ",") {
			t.Errorf("stray files named = %q; want %q", got, wantStray)
		}
		for _, hidden := range []string{".notes.txt", ".draft.md", ".git", ".cache"} {
			if strings.Contains(err.Error(), hidden) {
				t.Errorf("error names hidden entry %s:\n%v", hidden, err)
			}
		}
	})

	t.Run("stray files are reported with invalid definitions", func(t *testing.T) {
		_, err := Load(mapFS(map[string]string{
			"router.yml.bak": typeFile("router", "node"),
			"broken.yaml":    "types: [not: valid",
		}))
		if !errors.Is(err, ErrStrayFile) || !strings.Contains(err.Error(), "router.yml.bak") {
			t.Errorf("error does not name the stray file:\n%v", err)
		}
		if !strings.Contains(err.Error(), "broken.yaml") {
			t.Errorf("error does not name the invalid file:\n%v", err)
		}
	})

	dir := t.TempDir()
	writeAtomic(t, filepath.Join(dir, "edge.yaml"), typeFile("edge", "node"))

	t.Run("start is refused", func(t *testing.T) {
		sub := t.TempDir()
		writeAtomic(t, filepath.Join(sub, "edge.yaml"), typeFile("edge", "node"))
		writeAtomic(t, filepath.Join(sub, "router.YAML"), typeFile("lab-router", "node"))
		l, err := OpenDir(sub)
		if l != nil || !errors.Is(err, ErrStrayFile) || !strings.Contains(err.Error(), "router.YAML") {
			t.Fatalf("OpenDir = %v, %v; want no types and an error naming router.YAML", l, err)
		}
	})

	t.Run("a reload keeps the types in use", func(t *testing.T) {
		l, err := OpenDir(dir)
		if err != nil {
			t.Fatalf("OpenDir: %v", err)
		}
		events := watch(t, l)
		staged := filepath.Join(dir, ".wan")
		writeAtomic(t, filepath.Join(staged, "sdwan.yaml"), typeFile("sdwan", "node"))
		writeAtomic(t, filepath.Join(staged, "extra", "router.yml.bak"), typeFile("lab-router", "node"))
		writeAtomic(t, filepath.Join(staged, "extra", "notes.txt"), "")
		// One rename makes the whole change visible at once, so the watcher
		// sees a single new state.
		if err := os.Rename(staged, filepath.Join(dir, "wan")); err != nil {
			t.Fatal(err)
		}
		err = wantReloadError(t, events, "wan/extra/notes.txt")
		if !errors.Is(err, ErrStrayFile) || !strings.Contains(err.Error(), "wan/extra/router.yml.bak") {
			t.Errorf("reload error does not name every stray file:\n%v", err)
		}
		wantTypes(t, l, []string{"edge"}, []string{"sdwan", "lab-router"})

		if err := os.Rename(filepath.Join(dir, "wan", "extra"), filepath.Join(dir, "wan", ".extra")); err != nil {
			t.Fatal(err)
		}
		wantReload(t, events, Change{Added: []string{"sdwan"}})
	})
}
