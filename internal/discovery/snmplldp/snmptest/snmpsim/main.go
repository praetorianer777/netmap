// Command snmpsim runs a small simulated network of SNMP agents with
// LLDP-MIB tables, for the browser tests in web/e2e/journeys: a router
// core-1.lab at 127.0.0.41 linked to a switch access-1.lab at 127.0.0.42,
// which is linked to a switch access-2.lab at 127.0.0.43. All answer v2c
// with community lab-ro on one UDP port, which snmpsim prints as
// "snmpsim port <n>" on stdout. It runs until it is interrupted or its
// standard input closes, so that it ends with the test that started it.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/praetorianer777/netmap/internal/discovery/snmplldp/snmptest"
)

const (
	core    = "127.0.0.41"
	access1 = "127.0.0.42"
	access2 = "127.0.0.43"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "snmpsim:", err)
		os.Exit(1)
	}
}

func run() error {
	port, agents, err := snmptest.Serve([]string{core, access1, access2})
	if err != nil {
		return err
	}

	var c snmptest.MIB
	c.Local("core-1.lab", "02:00:00:00:01:01", snmptest.CapRouter)
	c.Port(1, "ge-0/0/1", "to access-1")
	c.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:01:02"), PortSubtype: 5, Port: []byte("Ethernet1"), SysName: "access-1.lab", Caps: snmptest.CapBridge, Mgmt: access1})
	agents[0].Set(c.Vars)

	var a1 snmptest.MIB
	a1.Local("access-1.lab", "02:00:00:00:01:02", snmptest.CapBridge)
	a1.Port(1, "Ethernet1", "to core-1")
	a1.Port(2, "Ethernet2", "to access-2")
	a1.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:01:01"), PortSubtype: 5, Port: []byte("ge-0/0/1"), SysName: "core-1.lab", Caps: snmptest.CapRouter, Mgmt: core})
	a1.Remote(0, 2, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:01:03"), PortSubtype: 5, Port: []byte("Ethernet1"), SysName: "access-2.lab", Caps: snmptest.CapBridge, Mgmt: access2})
	agents[1].Set(a1.Vars)

	var a2 snmptest.MIB
	a2.Local("access-2.lab", "02:00:00:00:01:03", snmptest.CapBridge)
	a2.Port(1, "Ethernet1", "to access-1")
	a2.Remote(0, 1, 1, snmptest.Remote{ChassisSubtype: 4, Chassis: snmptest.MACBytes("02:00:00:00:01:02"), PortSubtype: 5, Port: []byte("Ethernet2"), SysName: "access-1.lab", Caps: snmptest.CapBridge, Mgmt: access1})
	agents[2].Set(a2.Vars)

	fmt.Printf("snmpsim port %d\n", port)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		io.Copy(io.Discard, os.Stdin)
		stop()
	}()
	<-ctx.Done()

	failed := false
	for i, a := range agents {
		for _, err := range a.Close() {
			fmt.Fprintf(os.Stderr, "snmpsim: agent %d: %v\n", i, err)
			failed = true
		}
	}
	if failed {
		return fmt.Errorf("the agents met errors")
	}
	return nil
}
