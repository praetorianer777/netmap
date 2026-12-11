package lldpd_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/importer/lldpd"
	"github.com/praetorianer777/netmap/internal/req"
)

func TestNeighbourTypeFromCapabilities(t *testing.T) {
	req.Verifies(t, "NETMAP-R85")

	imp, ok := importer.Default().Get("lldpd")
	if !ok {
		t.Fatal("lldpd importer is not registered")
	}
	type capability struct {
		name    string
		enabled any
	}
	cases := []struct {
		name string
		caps []capability
		want string
	}{
		{"bridge and router enabled", []capability{{"Bridge", true}, {"Router", true}}, lldpd.TypeSwitch},
		{"bridge enabled", []capability{{"Bridge", true}}, lldpd.TypeSwitch},
		{"bridge enabled, router off", []capability{{"Bridge", true}, {"Router", false}}, lldpd.TypeSwitch},
		{"bridge and station enabled", []capability{{"Bridge", true}, {"Station", true}}, lldpd.TypeSwitch},
		{"bridge enabled as text", []capability{{"Bridge", "on"}}, lldpd.TypeSwitch},
		{"router enabled", []capability{{"Router", true}}, lldpd.TypeRouter},
		{"router enabled, bridge off", []capability{{"Bridge", false}, {"Router", true}}, lldpd.TypeRouter},
		{"router enabled as text", []capability{{"Router", "true"}}, lldpd.TypeRouter},
		{"bridge and router off", []capability{{"Bridge", false}, {"Router", false}}, lldpd.TypeServer},
		{"bridge off as text", []capability{{"Bridge", "off"}}, lldpd.TypeServer},
		{"station enabled", []capability{{"Station", true}}, lldpd.TypeServer},
		{"wlan enabled", []capability{{"Wlan", true}}, lldpd.TypeServer},
		{"no capability", nil, lldpd.TypeServer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var caps []string
			for _, cp := range c.caps {
				caps = append(caps, fmt.Sprintf(`{"type": %q, "enabled": %#v}`, cp.name, cp.enabled))
			}
			input := fmt.Sprintf(`{"lldp": {"interface": {"eth0": {
				"chassis": {"nb1": {"id": {"type": "local", "value": "NB1"}, "capability": [%s]}},
				"port": {"id": {"type": "ifname", "value": "p1"}}}}}}`, strings.Join(caps, ", "))
			frag, err := importer.ImportFor(imp, []byte(input), source, source)
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			if got := summarise(t, frag, source).devices["nb1"].typ; got != c.want {
				t.Errorf("neighbour type = %q; want %q", got, c.want)
			}
		})
	}
}
