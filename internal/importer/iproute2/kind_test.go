package iproute2

import (
	"os"
	"testing"
)

func TestKindTellsLinkFromAddr(t *testing.T) {
	for file, want := range map[string]string{"testdata/web01-link.json": InputLink, "testdata/web01-addr.json": InputAddr} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := (Importer{}).Kind(b); got != want {
			t.Errorf("Kind(%s) = %q, want %q", file, got, want)
		}
	}
}
