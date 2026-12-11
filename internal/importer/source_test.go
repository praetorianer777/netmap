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

type files struct{ kinded }

func (files) ReadsConfigFiles() {}

func TestSourceOfImporterHostAndKind(t *testing.T) {
	for _, tc := range []struct {
		name string
		imp  importer.Importer
		in   string
		o    importer.Origin
		want string
	}{
		{"kind and host", kinded{}, "addr", importer.Origin{Host: " Web01 "}, "importer:plain:web01:addr"},
		{"blank kind", kinded{}, " ", importer.Origin{Host: "web01"}, "importer:plain:web01:input"},
		{"no host, no kind", plain{}, "x", importer.Origin{}, "importer:plain:-:input"},
		{"network", kinded{}, "addr", importer.Origin{Host: "web01", Network: " site-a "}, "importer:plain:web01:addr:site-a"},
		{"default network", kinded{}, "addr", importer.Origin{Host: "web01", Network: importer.DefaultNetwork}, "importer:plain:web01:addr"},
		{"file of a file importer", files{}, "config", importer.Origin{Host: "web01", File: "/etc/netplan/01-netcfg.yaml"}, "importer:plain:web01:config/01-netcfg.yaml"},
		{"windows path", files{}, "config", importer.Origin{Host: "web01", File: `C:\tmp\a:b.yaml`}, "importer:plain:web01:config/a_b.yaml"},
		{"file importer without file", files{}, "config", importer.Origin{Host: "web01"}, "importer:plain:web01:config"},
		{"file of another importer", kinded{}, "link", importer.Origin{Host: "web01", File: "ip.json"}, "importer:plain:web01:link"},
	} {
		if got := importer.Source(tc.imp, []byte(tc.in), tc.o); got != tc.want {
			t.Errorf("%s: Source = %q, want %q", tc.name, got, tc.want)
		}
	}
}
