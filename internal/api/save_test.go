package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/importer"
)

func TestConfirmSavesGraph(t *testing.T) {
	live := openTypes(t)
	g := graph.New(live)
	var saved int
	var fail error
	s := NewForGraph(g, live, importer.Default(), func() error { saved++; return fail })
	c := client{t: t, s: s, doc: openAPIDoc(t)}

	var imp importJSON
	c.do(http.MethodPost, "/imports?source=netplan:web01&host=web01", readFile(t, "../importer/netplan/testdata/web01.yaml"), http.StatusCreated, &imp)
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
	if saved != 1 || len(g.Nodes()) == 0 {
		t.Fatalf("after confirm: saved %d times, graph holds %d nodes; want saved once into the given graph", saved, len(g.Nodes()))
	}

	fail = errors.New("disk full")
	c.do(http.MethodPost, "/imports?format=iproute2&source=iproute2:web01&host=web01", readFile(t, "../importer/iproute2/testdata/web01-link.json"), http.StatusCreated, &imp)
	var e errorJSON
	c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusInternalServerError, &e)
	if !strings.Contains(e.Error, "not saved") || !strings.Contains(e.Error, "disk full") {
		t.Errorf("confirm with a failing save = %q, want it to say the import was not saved and why", e.Error)
	}
}
