package kubectl

import (
	"os"
	"testing"
)

func TestKindNamesTheListedKinds(t *testing.T) {
	nodes := `{"kind":"List","items":[{"apiVersion":"v1","kind":"Node"},{"apiVersion":"v1","kind":"Secret"},{"apiVersion":"v1","kind":"Node"}]}`
	if got := (Importer{}).Kind([]byte(nodes)); got != "node" {
		t.Errorf("Kind(nodes and a secret) = %q, want node", got)
	}
	b, err := os.ReadFile("testdata/fake-cluster.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := (Importer{}).Kind(b); got == "node" || got == "list" {
		t.Errorf("Kind(whole cluster) = %q, want the kinds it lists", got)
	}
}
