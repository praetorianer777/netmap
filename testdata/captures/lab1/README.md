# lab1: captures of a real small network

These files were captured in a small real network: three Proxmox hosts, a
gateway, two switches, three access points and a desktop. They were
anonymised with `scripts/scrub` and reviewed by a person on 2026-12-11
before they were added here. Host names, domains, addresses and MAC
addresses are replacements; the structure of the network is real.

`TestRealCapturesImport` in `internal/merge` imports every file that an
importer reads, with the folder name as the host's name, and merges them
into one graph.

## Files

| File | Format | Importer |
|---|---|---|
| `host-01.snmpwalk`, `host-05.snmpwalk` … `host-10.snmpwalk` | `snmpwalk -On` output (numeric OIDs) of the network devices | waiting: no importer reads recorded SNMP walks yet |
| `host-02/` … `host-04/` | captures of the three Proxmox hosts | |
| `host-NN/interfaces` | ifupdown `/etc/network/interfaces` | waiting: Draft NETMAP-R131 |
| `host-NN/ip-link.json` | `ip -j link` | iproute2 |
| `host-NN/ip-addr.json` | `ip -j addr` | iproute2 |
| `host-NN/ip-neigh.json` | `ip -j neigh` | none: neighbour tables are not imported |
| `host-NN/ip-route.json` | `ip -j route` | none: routes are not imported |
| `host-NN/lldpctl.json` | `lldpctl -f json` | lldpd |
| `host-11/` | captures of the desktop | |
| `host-11/ip-route6.json` | `ip -j -6 route` | none: routes are not imported |
| `host-11/bpftool-net.json` | `bpftool net show -j` | bpftool |
| `host-11/bpftool-prog.json` | `bpftool prog show -j` | none: the bpftool importer reads `bpftool net` only |

The desktop has no `interfaces` file. The SNMP walks wait for an importer
of recorded walks; the discovery reads SNMP only from live devices.

## Known problems

The captures import without error, but the graph shows four problems:

- Each Proxmox host hears itself over LLDP on its firewall bridge ports
  (`fwpr*`, `fwln*`). The lldpd importer adds the host a second time, as a
  switch under its full name (such as `host-02.example.net`) with many
  links back to the server `host-02`. Draft NETMAP-R133 asks that a host
  that hears itself is not added as a neighbour.
- The switch reports its ports with an ID of subtype `local`, and the lldpd
  importer names such a port after its description. The scrub replaced the
  descriptions, so the switch ports are named "description 1",
  "description 2" and so on.
- `ip-link.json` and `ip-addr.json` were captured without `-d`, so the
  iproute2 importer gives `bond0` and `vmbr0` no kind. They are still
  recognisable by how they ride over their members.
- `host-11/bpftool-net.json` lists no attached programs, so it imports
  without adding anything.
