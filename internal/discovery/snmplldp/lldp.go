package snmplldp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// OIDs read from SNMPv2-MIB and LLDP-MIB, and the columns of LLDP-MIB tables.
const (
	oidSysName = "1.3.6.1.2.1.1.5.0"

	oidLLDP                = "1.0.8802.1.1.2.1"
	oidLocChassisIDSubtype = oidLLDP + ".3.1.0"
	oidLocChassisID        = oidLLDP + ".3.2.0"
	oidLocSysName          = oidLLDP + ".3.3.0"
	oidLocSysCapEnabled    = oidLLDP + ".3.6.0"
	oidLocPortEntry        = oidLLDP + ".3.7.1"
	oidRemEntry            = oidLLDP + ".4.1.1"
	oidRemManAddrEntry     = oidLLDP + ".4.2.1"
	colLocPortIDSubtype    = "2"
	colLocPortID           = "3"
	colLocPortDesc         = "4"
	colRemChassisIDSubtype = "4"
	colRemChassisID        = "5"
	colRemPortIDSubtype    = "6"
	colRemPortID           = "7"
	colRemPortDesc         = "8"
	colRemSysName          = "9"
	colRemSysCapEnabled    = "12"
	colRemManAddrIfSubtype = "3"
	chassisSubtypeMAC      = 4
	chassisSubtypeNetwork  = 5
	portSubtypeMAC         = 3
	portSubtypeNetwork     = 4
	portSubtypeIfName      = 5
	addrFamilyIPv4         = 1
	addrFamilyIPv6         = 2
)

// Bits of LldpSystemCapabilitiesMap; BITS number bit 0 as the most
// significant bit of the first octet.
const (
	capBridge = 2
	capRouter = 4
)

func capability(bits []byte, n int) bool {
	return n/8 < len(bits) && bits[n/8]&(0x80>>(n%8)) != 0
}

type port struct {
	name string
	mac  string
}

type neighbour struct {
	local     port
	remote    port
	chassisID string
	sysName   string
	caps      []byte
	mgmt      string
}

type agentInfo struct {
	chassisID  string
	sysName    string
	caps       []byte
	neighbours []neighbour
}

func (w *walker) poll(ctx context.Context, address string) (agentInfo, error) {
	c, err := w.cfg.Dial(ctx, w.cfg, address)
	if err != nil {
		return agentInfo{}, err
	}
	defer c.Close()

	scalars, err := c.Get(ctx, oidSysName, oidLocChassisIDSubtype, oidLocChassisID, oidLocSysName, oidLocSysCapEnabled)
	if err != nil {
		return agentInfo{}, err
	}
	s := map[string]any{}
	for _, v := range scalars {
		s[v.OID] = v.Value
	}
	info := agentInfo{
		chassisID: chassisID(integer(s[oidLocChassisIDSubtype]), octets(s[oidLocChassisID])),
		sysName:   cleanText(octets(s[oidSysName])),
		caps:      octets(s[oidLocSysCapEnabled]),
	}
	if info.sysName == "" {
		info.sysName = cleanText(octets(s[oidLocSysName]))
	}
	if info.chassisID == "" {
		return agentInfo{}, errors.New("agent reports no LLDP-MIB lldpLocChassisId")
	}

	locPorts, err := table(ctx, c, oidLocPortEntry)
	if err != nil {
		return agentInfo{}, fmt.Errorf("lldpLocPortTable: %w", err)
	}
	remotes, err := table(ctx, c, oidRemEntry)
	if err != nil {
		return agentInfo{}, fmt.Errorf("lldpRemTable: %w", err)
	}
	addrs, err := c.Walk(ctx, oidRemManAddrEntry+"."+colRemManAddrIfSubtype)
	if err != nil {
		return agentInfo{}, fmt.Errorf("lldpRemManAddrTable: %w", err)
	}
	mgmt := managementAddresses(addrs)

	for _, idx := range remotes.order {
		row := remotes.rows[idx]
		parts := strings.Split(idx, ".")
		if len(parts) != 3 {
			continue
		}
		n := neighbour{
			chassisID: chassisID(integer(row[colRemChassisIDSubtype]), octets(row[colRemChassisID])),
			sysName:   cleanText(octets(row[colRemSysName])),
			caps:      octets(row[colRemSysCapEnabled]),
			remote:    portName(integer(row[colRemPortIDSubtype]), octets(row[colRemPortID]), octets(row[colRemPortDesc])),
			mgmt:      mgmt[idx],
		}
		lp := locPorts.rows[parts[1]]
		n.local = portName(integer(lp[colLocPortIDSubtype]), octets(lp[colLocPortID]), octets(lp[colLocPortDesc]))
		if n.local.name == "" {
			n.local.name = parts[1]
		}
		if n.chassisID == "" || n.remote.name == "" {
			continue
		}
		info.neighbours = append(info.neighbours, n)
	}
	return info, nil
}

type rows struct {
	order []string
	rows  map[string]map[string]any
}

// table walks the conceptual row entry and groups its columns by index.
func table(ctx context.Context, c Client, entry string) (rows, error) {
	vars, err := c.Walk(ctx, entry)
	if err != nil {
		return rows{}, err
	}
	t := rows{rows: map[string]map[string]any{}}
	for _, v := range vars {
		rest, ok := strings.CutPrefix(v.OID, entry+".")
		if !ok {
			continue
		}
		col, idx, ok := strings.Cut(rest, ".")
		if !ok {
			continue
		}
		r, ok := t.rows[idx]
		if !ok {
			r = map[string]any{}
			t.rows[idx] = r
			t.order = append(t.order, idx)
		}
		r[col] = v.Value
	}
	return t, nil
}

// managementAddresses maps lldpRemTable indexes (timeMark.localPort.remIndex)
// to the first IPv4 address, else the first IPv6 address, of that
// neighbour. The address is part of the lldpRemManAddrTable index, as
// subtype, length and octets.
func managementAddresses(vars []Var) map[string]string {
	v4, v6 := map[string]string{}, map[string]string{}
	prefix := oidRemManAddrEntry + "." + colRemManAddrIfSubtype + "."
	for _, v := range vars {
		rest, ok := strings.CutPrefix(v.OID, prefix)
		if !ok {
			continue
		}
		parts := strings.Split(rest, ".")
		if len(parts) < 5 {
			continue
		}
		nums := make([]int, 0, len(parts)-3)
		valid := true
		for _, p := range parts[3:] {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n > 255 {
				valid = false
				break
			}
			nums = append(nums, n)
		}
		if !valid || nums[1] != len(nums)-2 {
			continue
		}
		raw := make([]byte, 0, nums[1])
		for _, n := range nums[2:] {
			raw = append(raw, byte(n))
		}
		a, ok := netip.AddrFromSlice(raw)
		if !ok {
			continue
		}
		idx := strings.Join(parts[:3], ".")
		switch {
		case nums[0] == addrFamilyIPv4 && a.Is4():
			if v4[idx] == "" {
				v4[idx] = a.String()
			}
		case nums[0] == addrFamilyIPv6 && a.Is6():
			if v6[idx] == "" {
				v6[idx] = a.String()
			}
		}
	}
	for idx, a := range v6 {
		if v4[idx] == "" {
			v4[idx] = a
		}
	}
	return v4
}

func octets(v any) []byte {
	b, _ := v.([]byte)
	return b
}

func integer(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case uint64:
		return int64(x)
	}
	return -1
}

func chassisID(subtype int64, id []byte) string {
	if len(id) == 0 {
		return ""
	}
	switch subtype {
	case chassisSubtypeMAC:
		if len(id) == 6 {
			return net.HardwareAddr(id).String()
		}
	case chassisSubtypeNetwork:
		if a := networkAddress(id); a != "" {
			return a
		}
	}
	return displayString(id)
}

func portName(subtype int64, id, desc []byte) port {
	if len(id) == 0 {
		return port{}
	}
	var p port
	value := displayString(id)
	switch subtype {
	case portSubtypeMAC:
		if len(id) == 6 {
			p.mac = net.HardwareAddr(id).String()
			value = p.mac
		}
	case portSubtypeNetwork:
		if a := networkAddress(id); a != "" {
			value = a
		}
	}
	p.name = value
	if subtype != portSubtypeIfName {
		if d := cleanText(desc); d != "" {
			p.name = d
		}
	}
	return p
}

// networkAddress reads an IANA address family octet followed by the address.
func networkAddress(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	a, ok := netip.AddrFromSlice(b[1:])
	if !ok || (b[0] == addrFamilyIPv4) != a.Is4() {
		return ""
	}
	return a.String()
}

func cleanText(b []byte) string {
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

// displayString gives printable octets as text and anything else as
// colon-separated hex, the way lldpd shows a binary ID.
func displayString(b []byte) string {
	s := cleanText(b)
	printable := utf8.ValidString(s) && s != ""
	for _, r := range s {
		if !unicode.IsPrint(r) {
			printable = false
			break
		}
	}
	if printable {
		return s
	}
	hex := make([]string, len(b))
	for i, c := range b {
		hex[i] = fmt.Sprintf("%02x", c)
	}
	return strings.Join(hex, ":")
}
