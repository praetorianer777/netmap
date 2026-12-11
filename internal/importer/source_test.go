package importer_test

import (
	"testing"

	"github.com/praetorianer777/netmap/internal/importer"
)

type plain struct{}

func (plain) Name() string                      { return "plain" }
func (plain) Detect([]byte) importer.Confidence { return importer.Certain }
func (plain) Import([]byte, string) (importer.Fragment, error) {
	return importer.Fragment{}, nil
}

type kinded struct{ plain }

func (kinded) Kind(input []byte) string { return string(input) }

func TestSourceOfImporterHostAndKind(t *testing.T) {
	for _, tc := range []struct {
		name string
		imp  importer.Importer
		in   string
		host string
		want string
	}{
		{"kind and host", kinded{}, "addr", " Web01 ", "importer:plain:web01:addr"},
		{"blank kind", kinded{}, " ", "web01", "importer:plain:web01:input"},
		{"no host, no kind", plain{}, "x", "", "importer:plain:-:input"},
	} {
		if got := importer.Source(tc.imp, []byte(tc.in), tc.host); got != tc.want {
			t.Errorf("%s: Source = %q, want %q", tc.name, got, tc.want)
		}
	}
}
