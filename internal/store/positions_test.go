package store

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
)

func TestPositionsMissingFileIsEmpty(t *testing.T) {
	s := open(t, t.TempDir())
	defer s.Close()
	if got := s.Positions(); got == nil || len(got) != 0 {
		t.Errorf("positions of a fresh data folder = %v, want an empty map", got)
	}
}

func TestPositionsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := map[graph.ID]Position{"a": {10, -20.5}, "gone": {0, 0}, "b": {1e-9, 3e12}}
	s := open(t, dir)
	must(t, s.SavePositions(want))
	must(t, s.Close())

	s = open(t, dir)
	defer s.Close()
	if got := s.Positions(); !maps.Equal(got, want) {
		t.Errorf("positions after reopen = %v, want %v", got, want)
	}
	data, err := os.ReadFile(filepath.Join(dir, PositionsFileName))
	must(t, err)
	if !strings.HasPrefix(string(data), `{"v":1,`) {
		t.Errorf("positions file = %s, want it to start with the version", data)
	}
	if fi, err := os.Stat(filepath.Join(dir, PositionsFileName)); err == nil && runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("positions file mode = %v, want 0600", fi.Mode().Perm())
	}
	if tmps, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(tmps) != 0 {
		t.Errorf("temporary files left behind: %v", tmps)
	}
}

func TestDamagedPositionsFileRefusesOpen(t *testing.T) {
	for _, content := range []string{
		``,
		`{"v":1,"positions":{"a":{"x":1,"y":2}}`,
		`not json`,
		`{"v":2,"positions":{}}`,
		`{"positions":{}}`,
		`{"v":1}`,
		`{"v":1,"positions":{"a":{"x":1,"y":2,"z":3}}}`,
		`{"v":1,"positions":{"":{"x":1,"y":2}}}`,
		`{"v":1,"positions":{}} {}`,
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, PositionsFileName)
		must(t, os.WriteFile(path, []byte(content), 0o600))
		s, err := Open(dir, anyTypes{}, nil)
		if err == nil {
			s.Close()
			t.Errorf("Open accepted positions file %q", content)
			continue
		}
		if !errors.Is(err, ErrPositionsDamaged) || !strings.Contains(err.Error(), path) {
			t.Errorf("Open with positions file %q: %v; want ErrPositionsDamaged naming %s", content, err, path)
		}
	}
}

func TestFailedPositionsSaveKeepsOldFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder the process cannot write to")
	}
	dir := t.TempDir()
	old := map[graph.ID]Position{"a": {1, 2}}
	s := open(t, dir)
	defer s.Close()
	must(t, s.SavePositions(old))

	must(t, os.Chmod(dir, 0o500))
	defer os.Chmod(dir, 0o700)
	if err := s.SavePositions(map[graph.ID]Position{"a": {9, 9}}); err == nil {
		t.Fatal("SavePositions into a read-only folder succeeded")
	}
	must(t, os.Chmod(dir, 0o700))

	got, err := readPositions(dir)
	must(t, err)
	if !maps.Equal(got, old) {
		t.Errorf("positions after a failed save = %v, want the old %v", got, old)
	}
}
