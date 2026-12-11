package snmplldp_test

import (
	"context"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/discovery/snmplldp"
	"github.com/praetorianer777/netmap/internal/discovery/snmplldp/snmptest"
	"github.com/praetorianer777/netmap/internal/graph"
	"github.com/praetorianer777/netmap/internal/merge"
	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/types"
)

func TestLinkLocalManagementAddressStoredWithoutZone(t *testing.T) {
	req.Verifies(t, "NETMAP-R126")

	const (
		agentAddr = "127.0.0.32"
		seed      = "fe80::1%eth0"
		source    = "snmp:zone"
	)
	port, agents := snmptest.Start(t, []string{agentAddr})
	var m snmptest.MIB
	m.Local("ll.lab", "02:00:00:00:00:32", snmptest.CapRouter)
	agents[0].Set(m.Vars)

	var dialled []string
	cfg := snmplldp.Config{
		Seeds: []string{seed}, Port: port, Version: snmplldp.V2c, Community: snmptest.Community,
		Timeout: 300 * time.Millisecond, Source: source,
		Dial: func(ctx context.Context, cfg snmplldp.Config, address string) (snmplldp.Client, error) {
			dialled = append(dialled, address)
			return snmplldp.NewClient(ctx, cfg, agentAddr)
		},
	}
	res, err := snmplldp.Discover(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(dialled) != 1 || dialled[0] != seed {
		t.Errorf("polled %v, want the seed %s with its zone", dialled, seed)
	}
	if cfg.Seeds[0] != seed {
		t.Errorf("run settings hold seed %q, want %q", cfg.Seeds[0], seed)
	}
	got := summarise(t, res.Fragment, source).devices["ll.lab"]
	if a := got.attrs["management-address"]; a != "fe80::1" {
		t.Errorf("management-address = %q, want fe80::1 without the zone", a)
	}

	reg, err := types.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New(reg)
	p, err := merge.Compute(g, reg, res.Fragment)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if err := merge.Apply(g, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
}
