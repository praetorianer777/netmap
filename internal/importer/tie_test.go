package importer_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
)

// tiedImporter is a fixedImporter whose fragment holds one node named
// after the importer, so that a test can tell which importer read an input.
type tiedImporter struct{ fixedImporter }

func (n tiedImporter) Import([]byte, string) (importer.Fragment, error) {
	return importer.Fragment{Nodes: []importer.NodeEntry{{Node: graph.Node{ID: graph.ID(n.name)}}}}, nil
}

func TestTiedImportersAreOfferedToUser(t *testing.T) {
	req.Verifies(t, "NETMAP-R81")
	reg := registryOf(t,
		tiedImporter{fixedImporter{name: "zeta", conf: 0.8}},
		tiedImporter{fixedImporter{name: "alpha", conf: 0.8}},
		tiedImporter{fixedImporter{name: "mid", conf: 0.8}},
		tiedImporter{fixedImporter{name: "weak", conf: 0.3}},
	)
	input := []byte("input")

	m, err := reg.Detect(input)
	if m.Importer != nil {
		t.Fatalf("Detect picked %s by itself; want no importer for a tie", m.Importer.Name())
	}
	amb, ok := errors.AsType[*importer.AmbiguousError](err)
	if !ok || !errors.Is(err, importer.ErrAmbiguous) {
		t.Fatalf("Detect error = %v; want an *AmbiguousError", err)
	}
	if want := []string{"alpha", "mid", "zeta"}; !slices.Equal(amb.Candidates, want) {
		t.Errorf("candidates = %q; want every tied importer %q and no weaker one", amb.Candidates, want)
	}

	for _, choice := range amb.Candidates {
		imp, ok := reg.Get(choice)
		if !ok {
			t.Fatalf("Get(%q) found no importer for an offered candidate", choice)
		}
		frag, err := importer.ImportFor(imp, input, "test", "")
		if err != nil {
			t.Fatalf("ImportFor(%s): %v", choice, err)
		}
		if len(frag.Nodes) != 1 || frag.Nodes[0].Node.ID != graph.ID(choice) {
			t.Errorf("import after choosing %s read %+v; want the chosen importer's fragment", choice, frag.Nodes)
		}
	}
}
