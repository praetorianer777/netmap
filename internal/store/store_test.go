package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/req"
)

type anyTypes struct{}

func (anyTypes) HasNodeType(string) bool              { return true }
func (anyTypes) HasLinkType(string) bool              { return true }
func (anyTypes) TypeLayer(string) (graph.Layer, bool) { return "", false }
func (anyTypes) AttrCheck(string, string) (func(string) error, bool) {
	return func(string) error { return nil }, true
}
func (anyTypes) AttrEqual(string, string) (func(a, b string) bool, bool) {
	return func(a, b string) bool { return a == b }, true
}
func (anyTypes) Required(string) []string { return nil }

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir, anyTypes{}, func(msg string) { t.Log(msg) })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// snapshot writes out everything a graph shows, with times in UTC, so that
// two graphs can be compared as text.
func snapshot(g *graph.Graph) string {
	var b strings.Builder
	value := func(id graph.ID) {
		for _, v := range g.Attrs(id) {
			fmt.Fprintf(&b, "  %s/%s=%q by %s at %s\n", v.Name, v.State, v.Value.Value, v.Source, v.At.UTC().Format(time.RFC3339Nano))
		}
		fmt.Fprintf(&b, "  over %v carries %v\n", g.RidesOver(id), g.Carries(id))
	}
	for _, loc := range g.Locations() {
		fmt.Fprintf(&b, "location %+v nodes %v\n", loc, g.NodesIn(loc.ID))
	}
	for _, n := range g.Nodes() {
		loc, _ := g.LocationOf(n.ID)
		fmt.Fprintf(&b, "node %+v in %q\n", n, loc.ID)
		value(n.ID)
	}
	for _, l := range g.Links() {
		fmt.Fprintf(&b, "link %+v\n", l)
		value(l.ID)
	}
	for _, c := range g.Changes(time.Time{}, time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)) {
		c.At = c.At.UTC()
		fmt.Fprintf(&b, "change %+v\n", c)
	}
	return b.String()
}

func TestHistorySurvivesRestart(t *testing.T) {
	req.Verifies(t, "NETMAP-R63")

	dir := t.TempDir()
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var ts [6]time.Time
	for i := range ts {
		ts[i] = t0.Add(time.Duration(i) * time.Hour)
	}
	clock := ts[1]
	s := open(t, dir)
	g := s.Graph()
	g.SetClock(func() time.Time { return clock })

	must(t, g.AddLocation(graph.Location{ID: "eu", Level: graph.Region, Source: "user:alice"}))
	must(t, g.AddLocation(graph.Location{ID: "fra", Name: "Frankfurt", Level: graph.Site, Parent: "eu"}))
	must(t, g.AddNode(graph.Node{ID: "sw1", Type: "switch", Layer: graph.Physical, Source: "collector:snmp"},
		graph.AttrValue{Name: "hostname", State: graph.Observed, Value: "sw1", Source: "collector:snmp"},
		graph.AttrValue{Name: "mtu", State: graph.Intended, Value: "1500", Source: "user:alice"}))
	must(t, g.AddNode(graph.Node{ID: "sw2", Type: "switch", Layer: graph.Physical}))
	must(t, g.Place("sw1", "eu", "user:test"))

	clock = ts[2]
	must(t, g.AddLink(graph.Link{ID: "cable1", Type: "cable", Layer: graph.Physical, A: "sw1", B: "sw2", Source: "collector:lldp"},
		graph.AttrValue{Name: "length-m", State: graph.Intended, Value: "5", Source: "user:alice"}))
	must(t, g.AddLink(graph.Link{ID: "tunnel", Type: "vxlan", Layer: graph.Overlay, A: "sw1", B: "sw2"}))
	must(t, g.AddRidesOver("tunnel", "cable1", "user:test"))

	clock = ts[3]
	must(t, g.SetAttr("sw1", graph.Intended, "mtu", "9216", "user:bob"))
	must(t, g.Place("sw1", "fra", "user:test"))
	must(t, g.Place("sw2", "fra", "user:test"))
	must(t, g.SetType("sw1", "router", "user:test"))

	clock = ts[4]
	must(t, g.RemoveRidesOver("tunnel", "cable1", ""))
	must(t, g.RemoveLink("tunnel", ""))
	must(t, g.RemoveAttr("sw1", "hostname", graph.Observed, ""))

	clock = ts[5]
	must(t, g.RemoveLink("cable1", ""))
	must(t, g.RemoveNode("sw2", ""))

	probes := []time.Time{t0}
	for _, at := range ts[1:] {
		probes = append(probes, at.Add(-time.Minute), at, at.Add(time.Minute))
	}
	before := map[time.Time]string{}
	for _, at := range probes {
		before[at] = snapshot(g.At(at))
	}
	current := snapshot(g)
	must(t, s.Close())

	s = open(t, dir)
	defer s.Close()
	g = s.Graph()
	for _, at := range probes {
		if got := snapshot(g.At(at)); got != before[at] {
			t.Errorf("At(%s) after restart:\n%s\nwant:\n%s", at.Format(time.RFC3339), got, before[at])
		}
	}
	if got := snapshot(g); got != current {
		t.Errorf("graph after restart:\n%s\nwant:\n%s", got, current)
	}

	clock = ts[2]
	g.SetClock(func() time.Time { return clock })
	must(t, g.AddNode(graph.Node{ID: "sw3", Type: "switch", Layer: graph.Physical}))
	changes := g.Changes(ts[4], ts[5].Add(time.Hour))
	if last := changes[len(changes)-1]; last.ID != "sw3" || last.At.Before(ts[5]) {
		t.Errorf("change after restart with an earlier clock = %+v, want sw3 at or after %s", last, ts[5])
	}
	if s.Sync() != nil {
		t.Fatal(s.Sync())
	}
}

func TestOpenCreatesMissingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	s := open(t, dir)
	defer s.Close()
	if n := len(s.Graph().Nodes()); n != 0 {
		t.Errorf("new store holds %d nodes, want none", n)
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("history file mode = %v, want 0600", info.Mode().Perm())
	}
}

func writeHistory(t *testing.T, dir string) string {
	t.Helper()
	s := open(t, dir)
	g := s.Graph()
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	g.SetClock(func() time.Time { return clock })
	for _, id := range []graph.ID{"a", "b", "c"} {
		must(t, g.AddNode(graph.Node{ID: id, Type: "switch", Layer: graph.L2}))
		clock = clock.Add(time.Hour)
	}
	must(t, s.Close())
	return filepath.Join(dir, FileName)
}

func TestTruncatedLastLineIsDropped(t *testing.T) {
	dir := t.TempDir()
	path := writeHistory(t, dir)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(path, data[:len(data)-10], 0o600))

	var warned []string
	s, err := Open(dir, anyTypes{}, func(msg string) { warned = append(warned, msg) })
	if err != nil {
		t.Fatalf("Open with a cut-off last line: %v", err)
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "line 3") {
		t.Errorf("warnings = %q, want one naming line 3", warned)
	}
	var ids []graph.ID
	for _, n := range s.Graph().Nodes() {
		ids = append(ids, n.ID)
	}
	if fmt.Sprint(ids) != "[a b]" {
		t.Errorf("nodes after dropping the last line = %v, want [a b]", ids)
	}

	must(t, s.Graph().AddNode(graph.Node{ID: "d", Type: "switch", Layer: graph.L2}))
	must(t, s.Close())
	s = open(t, dir)
	defer s.Close()
	if n := len(s.Graph().Nodes()); n != 3 {
		t.Errorf("after appending to a repaired history: %d nodes, want 3", n)
	}
}

func TestDamagedMiddleLineRefusesToOpen(t *testing.T) {
	dir := t.TempDir()
	path := writeHistory(t, dir)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(data), "\n")
	lines[1] = `{"v":1,"kind":"node-added","at":` + "\n"
	must(t, os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600))

	_, err = Open(dir, anyTypes{}, nil)
	if !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("Open with a damaged line 2 = %v, want ErrDamaged naming line 2", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != strings.Join(lines, "") {
		t.Error("Open changed a damaged history it refused")
	}
}

func TestUnknownVersionRefusesToOpen(t *testing.T) {
	dir := t.TempDir()
	path := writeHistory(t, dir)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"v":2,"kind":"node-added","at":"2027-01-01T00:00:00Z"}` + "\n")
	f.Close()

	if _, err := Open(dir, anyTypes{}, nil); !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("Open with a version 2 record = %v, want an error naming the version", err)
	}
}

func TestLocationWithoutNameOpens(t *testing.T) {
	dir := t.TempDir()
	line := `{"v":1,"kind":"location-added","at":"2026-12-01T09:00:00Z","location":{"id":"eu","level":"region"}}` + "\n"
	must(t, os.WriteFile(filepath.Join(dir, FileName), []byte(line), 0o600))

	s := open(t, dir)
	defer s.Close()
	loc, ok := s.Graph().Location("eu")
	if !ok || loc != (graph.Location{ID: "eu", Level: graph.Region, Source: graph.UnknownSource}) {
		t.Fatalf("location from a line without a name = %+v, %v; want region eu with an empty name and an unknown source", loc, ok)
	}
}

func TestRecordOutOfOrderRefusesToOpen(t *testing.T) {
	dir := t.TempDir()
	path := writeHistory(t, dir)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"v":1,"kind":"node-added","at":"2020-01-01T00:00:00Z","node":{"id":"z","type":"switch","layer":"l2"}}` + "\n")
	f.Close()

	_, err = Open(dir, anyTypes{}, nil)
	if !errors.Is(err, graph.ErrInvalidRecord) || !strings.Contains(err.Error(), "line 4") {
		t.Fatalf("Open with a record before its predecessor = %v, want ErrInvalidRecord naming line 4", err)
	}
}

func TestSecondOpenIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no file locking on this platform")
	}
	dir := t.TempDir()
	s := open(t, dir)
	if s2, err := Open(dir, anyTypes{}, nil); err == nil {
		s2.Close()
		t.Fatal("a second Open of a folder in use succeeded")
	}
	must(t, s.Close())
	s = open(t, dir)
	must(t, s.Close())
}

// noTypes defines no type, as after a reload that removed every type the
// stored graph uses.
type noTypes struct{ anyTypes }

func (noTypes) HasNodeType(string) bool { return false }
func (noTypes) HasLinkType(string) bool { return false }

func TestGraphOfUndefinedTypesOpens(t *testing.T) {
	dir := t.TempDir()
	writeHistory(t, dir)
	s, err := Open(dir, noTypes{}, func(msg string) { t.Errorf("unexpected warning: %s", msg) })
	if err != nil {
		t.Fatalf("open with the stored types no longer defined: %v", err)
	}
	defer s.Close()
	nodes, _ := s.Graph().UndefinedTypes()
	if len(nodes) != 3 {
		t.Errorf("got %d nodes of undefined types, want 3", len(nodes))
	}
}
