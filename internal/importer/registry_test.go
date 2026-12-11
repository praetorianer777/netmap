package importer_test

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
)

// hostsImporter and pairImporter stand for importers written after the
// registry: they live outside package importer and use only its exported
// API, which is all a new importer may rely on.
type hostsImporter struct{}

func (hostsImporter) Name() string { return "hosts" }

func (hostsImporter) Detect(input []byte) importer.Confidence {
	if bytes.HasPrefix(input, []byte("host ")) {
		return importer.Certain
	}
	return importer.None
}

func (hostsImporter) Import(input []byte, source string) (importer.Fragment, error) {
	name, ok := bytes.CutPrefix(input, []byte("host "))
	if !ok {
		return importer.Fragment{}, errors.New("not a hosts input")
	}
	return importer.Fragment{Nodes: []importer.NodeEntry{{
		Node:  graph.Node{ID: "h", Type: "device", Layer: graph.Physical},
		Attrs: []graph.AttrValue{{Name: "hostname", State: graph.Observed, Value: string(name), Source: source}},
	}}}, nil
}

type pairImporter struct{}

func (pairImporter) Name() string { return "pair" }

func (pairImporter) Detect(input []byte) importer.Confidence {
	if bytes.Contains(input, []byte("<->")) {
		return 0.5
	}
	return importer.None
}

func (pairImporter) Import(input []byte, source string) (importer.Fragment, error) {
	return importer.Fragment{
		Nodes: []importer.NodeEntry{
			{Node: graph.Node{ID: "a", Type: "interface", Layer: graph.L2}},
			{Node: graph.Node{ID: "b", Type: "interface", Layer: graph.L2}},
		},
		Links: []importer.LinkEntry{{
			Link:  graph.Link{ID: "ab", Type: "ethernet", Layer: graph.L2, A: "a", B: "b"},
			Attrs: []graph.AttrValue{{Name: "label", State: graph.Intended, Value: string(input), Source: source}},
		}},
		RidesOver: []importer.RidesOver{{Upper: "ab", Lower: "a"}},
	}, nil
}

func init() {
	for _, imp := range []importer.Importer{pairImporter{}, hostsImporter{}} {
		if err := importer.Register(imp); err != nil {
			panic(err)
		}
	}
}

type namedImporter struct {
	hostsImporter
	name string
}

func (n namedImporter) Name() string { return n.name }

func TestRegistryUsesAnyImporter(t *testing.T) {
	req.Verifies(t, "NETMAP-R39")

	reg := importer.Default()

	var names []string
	for _, imp := range reg.List() {
		names = append(names, imp.Name())
	}
	if want := []string{"hosts", "pair"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("List() names = %q; want %q", names, want)
	}

	cases := []struct {
		name   string
		input  string
		detect importer.Confidence
		want   importer.Fragment
	}{
		{"hosts", "host core1", importer.Certain, importer.Fragment{Nodes: []importer.NodeEntry{{
			Node:  graph.Node{ID: "h", Type: "device", Layer: graph.Physical},
			Attrs: []graph.AttrValue{{Name: "hostname", State: graph.Observed, Value: "core1", Source: "importer:hosts"}},
		}}}},
		{"pair", "a<->b", 0.5, importer.Fragment{
			Nodes: []importer.NodeEntry{
				{Node: graph.Node{ID: "a", Type: "interface", Layer: graph.L2}},
				{Node: graph.Node{ID: "b", Type: "interface", Layer: graph.L2}},
			},
			Links: []importer.LinkEntry{{
				Link:  graph.Link{ID: "ab", Type: "ethernet", Layer: graph.L2, A: "a", B: "b"},
				Attrs: []graph.AttrValue{{Name: "label", State: graph.Intended, Value: "a<->b", Source: "importer:pair"}},
			}},
			RidesOver: []importer.RidesOver{{Upper: "ab", Lower: "a"}},
		}},
	}
	for _, c := range cases {
		imp, ok := reg.Get(c.name)
		if !ok {
			t.Fatalf("Get(%q) found nothing", c.name)
		}
		if got := imp.Detect([]byte(c.input)); got != c.detect {
			t.Errorf("%s: Detect(%q) = %v; want %v", c.name, c.input, got, c.detect)
		}
		if got := imp.Detect([]byte("unrelated")); got != importer.None {
			t.Errorf("%s: Detect(unrelated) = %v; want None", c.name, got)
		}
		got, err := imp.Import([]byte(c.input), "importer:"+c.name)
		if err != nil {
			t.Fatalf("%s: Import: %v", c.name, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Import = %+v; want %+v", c.name, got, c.want)
		}
	}
	if _, ok := reg.Get("netplan"); ok {
		t.Errorf("Get(netplan) found an importer that was never registered")
	}

	own := importer.NewRegistry()
	if err := own.Register(hostsImporter{}); err != nil {
		t.Fatalf("Register into own registry: %v", err)
	}
	if got := own.List(); len(got) != 1 || got[0].Name() != "hosts" {
		t.Errorf("own registry List() = %v; want only hosts", got)
	}

	bad := []struct {
		name string
		imp  importer.Importer
		want error
	}{
		{"nil", nil, importer.ErrNilImporter},
		{"empty name", namedImporter{name: ""}, importer.ErrEmptyName},
		{"duplicate name", namedImporter{name: "pair"}, importer.ErrDuplicateName},
	}
	for _, b := range bad {
		if err := importer.Register(b.imp); !errors.Is(err, b.want) {
			t.Errorf("Register(%s) = %v; want %v", b.name, err, b.want)
		}
	}
	if got := len(reg.List()); got != 2 {
		t.Errorf("after rejected registrations List() has %d importers; want 2", got)
	}
	if imp, _ := reg.Get("pair"); imp != (pairImporter{}) {
		t.Errorf("duplicate registration replaced pair with %T", imp)
	}
}

type hostedImporter struct{ hostsImporter }

func (hostedImporter) ImportHost(input []byte, source, host string) (importer.Fragment, error) {
	if host == "" {
		return importer.Fragment{}, importer.ErrHostNeeded
	}
	return importer.Fragment{Nodes: []importer.NodeEntry{{
		Node:  graph.Node{ID: "h", Type: "device", Layer: graph.Physical},
		Attrs: []graph.AttrValue{{Name: "hostname", State: graph.Observed, Value: host, Source: source}},
	}}}, nil
}

func TestImportForPassesHost(t *testing.T) {
	in := []byte("host db01")
	if _, err := importer.ImportFor(hostsImporter{}, in, "s", "web01"); !errors.Is(err, importer.ErrHostNotTaken) {
		t.Errorf("ImportFor(hosts, host web01) error = %v; want ErrHostNotTaken", err)
	}
	if _, err := importer.ImportFor(hostsImporter{}, in, "s", ""); err != nil {
		t.Errorf("ImportFor(hosts, no host): %v", err)
	}
	if _, err := importer.ImportFor(hostedImporter{}, in, "s", ""); !errors.Is(err, importer.ErrHostNeeded) {
		t.Errorf("ImportFor(hosted, no host) error = %v; want ErrHostNeeded", err)
	}
	frag, err := importer.ImportFor(hostedImporter{}, in, "s", "web01")
	if err != nil || frag.Nodes[0].Attrs[0].Value != "web01" {
		t.Errorf("ImportFor(hosted, host web01) = %+v, %v; want hostname web01", frag, err)
	}
}
