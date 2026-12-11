package snmplldp

import (
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestDeviceTypeFromCapabilities(t *testing.T) {
	req.Verifies(t, "NETMAP-R85")

	const (
		station = 0x01
		router  = 0x08
		bridge  = 0x20
	)
	cases := []struct {
		name   string
		own    []byte
		remote []byte
		want   string
	}{
		{"bridge and router", []byte{bridge | router, 0}, nil, "switch"},
		{"bridge", []byte{bridge, 0}, nil, "switch"},
		{"bridge and station", []byte{bridge | station, 0}, nil, "switch"},
		{"router", []byte{router, 0}, nil, "router"},
		{"station", []byte{station, 0}, nil, "server"},
		{"nothing enabled", []byte{0, 0}, nil, "server"},
		{"no capabilities reported", nil, nil, "server"},
		{"only neighbours report bridge", nil, []byte{bridge}, "switch"},
		{"only neighbours report router", nil, []byte{router}, "router"},
		{"own report wins over neighbours'", []byte{router, 0}, []byte{bridge | router}, "router"},
	}
	for _, c := range cases {
		d := device{ownCaps: c.own, remCaps: c.remote}
		if got := d.deviceType(); got != c.want {
			t.Errorf("%s: type = %q; want %q", c.name, got, c.want)
		}
	}
}
