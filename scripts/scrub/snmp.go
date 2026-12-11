package main

import (
	"encoding/hex"
	"fmt"
	"math/bits"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

var (
	snmpLineRe = regexp.MustCompile(`^(\.?)(\d+(?:\.\d+)*) = (.*)$`)
	snmpTypeRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9 -]*): ?(.*)$`)
)

type snmpRec struct {
	line int
	dot  bool
	oid  []uint64
	typ  string
	val  string
}

type snmpFile struct {
	recs    []*snmpRec
	trailNL bool
}

func isSNMP(data []byte) bool {
	for _, l := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(l) != "" {
			return snmpLineRe.MatchString(strings.TrimRight(l, "\r"))
		}
	}
	return false
}

func parseOID(s string) ([]uint64, bool) {
	s = strings.TrimPrefix(s, ".")
	parts := strings.Split(s, ".")
	oid := make([]uint64, len(parts))
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return nil, false
		}
		oid[i] = v
	}
	return oid, true
}

func oidString(oid []uint64) string {
	parts := make([]string, len(oid))
	for i, v := range oid {
		parts[i] = strconv.FormatUint(v, 10)
	}
	return strings.Join(parts, ".")
}

func parseSNMP(file string, data []byte) (*snmpFile, error) {
	text := string(data)
	f := &snmpFile{trailNL: strings.HasSuffix(text, "\n")}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		mm := snmpLineRe.FindStringSubmatch(l)
		if mm == nil {
			if len(f.recs) == 0 {
				return nil, fmt.Errorf("%s:%d: not an snmpwalk -On line", file, i+1)
			}
			r := f.recs[len(f.recs)-1]
			r.val += "\n" + l
			continue
		}
		oid, ok := parseOID(mm[2])
		if !ok {
			return nil, fmt.Errorf("%s:%d: bad OID", file, i+1)
		}
		r := &snmpRec{line: i + 1, dot: mm[1] == ".", oid: oid, val: mm[3]}
		if tm := snmpTypeRe.FindStringSubmatch(mm[3]); tm != nil {
			r.typ, r.val = tm[1], tm[2]
		}
		f.recs = append(f.recs, r)
	}
	return f, nil
}

func (f *snmpFile) encode() []byte {
	var b strings.Builder
	for i, r := range f.recs {
		if i > 0 {
			b.WriteByte('\n')
		}
		if r.dot {
			b.WriteByte('.')
		}
		b.WriteString(oidString(r.oid))
		b.WriteString(" = ")
		if r.typ != "" {
			b.WriteString(r.typ)
			b.WriteString(": ")
		}
		b.WriteString(r.val)
	}
	if f.trailNL {
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

const (
	sysDescr = "1.3.6.1.2.1.1.1"
	sysName  = "1.3.6.1.2.1.1.5"
)

var snmpColumns = map[string]string{
	sysDescr:                       "sysdescr",
	"1.3.6.1.2.1.1.4":              "contact",
	sysName:                        "host",
	"1.3.6.1.2.1.1.6":              "location",
	"1.3.6.1.2.1.31.1.1.1.18":      "description",
	"1.3.6.1.2.1.47.1.1.1.1.11":    "serial",
	"1.3.6.1.2.1.47.1.1.1.1.15":    "serial",
	"1.0.8802.1.1.2.1.3.2":         "chassis",
	"1.0.8802.1.1.2.1.3.3":         "host",
	"1.0.8802.1.1.2.1.3.4":         "description",
	"1.0.8802.1.1.2.1.3.7.1.3":     "portid",
	"1.0.8802.1.1.2.1.3.7.1.4":     "description",
	"1.0.8802.1.1.2.1.4.1.1.5":     "chassis",
	"1.0.8802.1.1.2.1.4.1.1.7":     "portid",
	"1.0.8802.1.1.2.1.4.1.1.8":     "description",
	"1.0.8802.1.1.2.1.4.1.1.9":     "host",
	"1.0.8802.1.1.2.1.4.1.1.10":    "description",
	"1.3.6.1.4.1.9.9.23.1.2.1.1.6": "host",
	"1.3.6.1.4.1.9.9.23.1.2.1.1.4": "inet",
}

// Secret tables: the SNMP community table and the USM user table.
var snmpSecretTables = []string{"1.3.6.1.6.3.18.1.1", "1.3.6.1.6.3.15.1.2.2"}

func columnOf(oid []uint64) string {
	s := oidString(oid)
	for {
		if r, ok := snmpColumns[s]; ok {
			return r
		}
		i := strings.LastIndexByte(s, '.')
		if i < 0 {
			return ""
		}
		s = s[:i]
	}
}

func hasPrefix(oid []uint64, p string) bool {
	s := oidString(oid)
	return s == p || strings.HasPrefix(s, p+".")
}

type idxPart int

const (
	pInt idxPart = iota
	pIP4
	pMask
	pInet
	pMAC
	pIP6
	pPfx
	pOIDLen
)

// snmpIndexes lists tables whose row index encodes addresses, by entry OID.
var snmpIndexes = []struct {
	entry string
	parts []idxPart
}{
	{"1.3.6.1.2.1.4.20.1", []idxPart{pIP4}},
	{"1.3.6.1.2.1.4.21.1", []idxPart{pIP4}},
	{"1.3.6.1.2.1.4.22.1", []idxPart{pInt, pIP4}},
	{"1.3.6.1.2.1.3.1.1", []idxPart{pInt, pInt, pIP4}},
	{"1.3.6.1.2.1.4.24.4.1", []idxPart{pIP4, pMask, pInt, pIP4}},
	{"1.3.6.1.2.1.6.13.1", []idxPart{pIP4, pInt, pIP4, pInt}},
	{"1.3.6.1.2.1.7.5.1", []idxPart{pIP4, pInt}},
	{"1.3.6.1.2.1.4.34.1", []idxPart{pInet}},
	{"1.3.6.1.2.1.4.35.1", []idxPart{pInt, pInet}},
	{"1.3.6.1.2.1.4.32.1", []idxPart{pInt, pInet, pPfx}},
	{"1.3.6.1.2.1.4.24.7.1", []idxPart{pInet, pPfx, pOIDLen, pInt, pInet}},
	{"1.3.6.1.2.1.6.19.1", []idxPart{pInet, pInt, pInet, pInt}},
	{"1.3.6.1.2.1.6.20.1", []idxPart{pInet, pInt}},
	{"1.3.6.1.2.1.7.7.1", []idxPart{pInet, pInt, pInet, pInt, pInt}},
	{"1.3.6.1.2.1.17.4.3.1", []idxPart{pMAC}},
	{"1.3.6.1.2.1.17.7.1.2.2.1", []idxPart{pInt, pMAC}},
	{"1.0.8802.1.1.2.1.4.2.1", []idxPart{pInt, pInt, pInt, pInet}},
	{"1.0.8802.1.1.2.1.3.8.1", []idxPart{pInet}},
	{"1.3.6.1.2.1.55.1.8.1", []idxPart{pInt, pIP6}},
}

type span struct {
	at, n int
	addr  netip.Addr
	mac   []byte
	pfx   int
}

func bytesAt(oid []uint64, at, n int) ([]byte, bool) {
	if at+n > len(oid) {
		return nil, false
	}
	b := make([]byte, n)
	for i := range b {
		if oid[at+i] > 255 {
			return nil, false
		}
		b[i] = byte(oid[at+i])
	}
	return b, true
}

func maskLen(b []byte) int {
	v := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	return bits.LeadingZeros32(^v)
}

func decodeIndex(oid []uint64) []span {
	var spans []span
	for _, t := range snmpIndexes {
		entry, _ := parseOID(t.entry)
		if len(oid) <= len(entry)+1 || !hasPrefix(oid, t.entry) {
			continue
		}
		at := len(entry) + 1
		for _, p := range t.parts {
			switch p {
			case pInt, pPfx:
				if at >= len(oid) {
					return spans
				}
				if p == pPfx && len(spans) > 0 {
					spans[len(spans)-1].pfx = int(oid[at])
				}
				at++
			case pIP4, pMask, pIP6, pMAC:
				n := map[idxPart]int{pIP4: 4, pMask: 4, pIP6: 16, pMAC: 6}[p]
				b, ok := bytesAt(oid, at, n)
				if !ok {
					return spans
				}
				switch p {
				case pIP4, pIP6:
					spans = append(spans, span{at: at, n: n, addr: addrFrom(b), pfx: -1})
				case pMAC:
					spans = append(spans, span{at: at, n: n, mac: b, pfx: -1})
				case pMask:
					if len(spans) > 0 {
						spans[len(spans)-1].pfx = maskLen(b)
					}
				}
				at += n
			case pInet:
				if at+1 >= len(oid) {
					return spans
				}
				typ, n := oid[at], int(oid[at+1])
				at += 2
				b, ok := bytesAt(oid, at, n)
				if !ok {
					return spans
				}
				switch {
				case (typ == 1 || typ == 3) && n >= 4:
					spans = append(spans, span{at: at, n: 4, addr: addrFrom(b[:4]), pfx: -1})
				case (typ == 2 || typ == 4) && n >= 16:
					spans = append(spans, span{at: at, n: 16, addr: addrFrom(b[:16]), pfx: -1})
				}
				at += n
			case pOIDLen:
				if at >= len(oid) {
					return spans
				}
				at += 1 + int(oid[at])
			}
		}
		return spans
	}
	return spans
}

func (m *Mapper) collectOID(oid []uint64) {
	for _, s := range decodeIndex(oid) {
		if s.mac != nil {
			m.seenMAC[string(s.mac)] = true
			continue
		}
		m.see(s.addr)
		if s.pfx >= 0 {
			if p, err := s.addr.Prefix(s.pfx); err == nil {
				m.addKnown(p)
			}
		}
	}
}

func (m *Mapper) scrubOID(oid []uint64) []uint64 {
	out := append([]uint64(nil), oid...)
	done := make([]bool, len(oid))
	for _, s := range decodeIndex(oid) {
		var b []byte
		if s.mac != nil {
			b = m.MapMAC(s.mac)
		} else {
			b = m.MapAddr(s.addr).AsSlice()
		}
		for i := range s.n {
			out[s.at+i] = uint64(b[i])
			done[s.at+i] = true
		}
	}
	// Tables not listed above: replace runs of sub-identifiers that spell
	// an address or MAC seen elsewhere in this run.
	for i := 7; i < len(oid); i++ {
		if done[i] {
			continue
		}
		if b, ok := bytesAt(oid, i, 6); ok && m.seenMAC[string(b)] && !anyDone(done, i, 6) {
			f := m.MapMAC(b)
			for k := range 6 {
				out[i+k], done[i+k] = uint64(f[k]), true
			}
			i += 5
			continue
		}
		if b, ok := bytesAt(oid, i, 4); ok && !anyDone(done, i, 4) {
			if a := addrFrom(b); m.seenV4[a] && !keeps(a) {
				f := m.MapAddr(a).As4()
				for k := range 4 {
					out[i+k], done[i+k] = uint64(f[k]), true
				}
				i += 3
			}
		}
	}
	return out
}

func anyDone(done []bool, at, n int) bool {
	for i := at; i < at+n; i++ {
		if done[i] {
			return true
		}
	}
	return false
}

func unquote(v string) (string, bool) {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		return v[1 : len(v)-1], true
	}
	return v, false
}

func quoteLike(s string, quoted bool) string {
	if quoted {
		return `"` + s + `"`
	}
	return s
}

func parseHex(v string) ([]byte, bool) {
	f := strings.Fields(v)
	b := make([]byte, 0, len(f))
	for _, x := range f {
		if len(x) != 2 {
			return nil, false
		}
		d, err := hex.DecodeString(x)
		if err != nil {
			return nil, false
		}
		b = append(b, d[0])
	}
	return b, true
}

func formatHex(b []byte, like string) string {
	s := hexJoin(b, " ", true)
	if strings.HasSuffix(like, " ") {
		s += " "
	}
	return s
}

func printable(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return len(b) > 0
}

var (
	apRe     = regexp.MustCompile(`(?i)access point|\bUAP|\bU6|\bU7|\bAP\b|wireless`)
	switchRe = regexp.MustCompile(`(?i)switch|\bUSW|\bUS-?\d|\bUSL`)
	routerRe = regexp.MustCompile(`(?i)router|gateway|firewall|\bUCG|\bUDM|\bUDR|\bUXG|\bUSG|\bER-?\d|edgeos`)
)

// deviceKind keeps only what kind of device a sysDescr names, since model
// and firmware strings identify the network.
func deviceKind(descr string) string {
	switch {
	case apRe.MatchString(descr):
		return "access point"
	case switchRe.MatchString(descr):
		return "switch"
	case routerRe.MatchString(descr):
		return "router"
	}
	return "device"
}

func noValue(r *snmpRec) bool {
	return r.typ == "" && (strings.HasPrefix(r.val, "No Such") || strings.HasPrefix(r.val, "No more variables"))
}

func (m *Mapper) collectSNMP(file string, f *snmpFile) error {
	for _, r := range f.recs {
		for _, t := range snmpSecretTables {
			if hasPrefix(r.oid, t) {
				return refusal{file, r.line, "SNMP community or user secret"}
			}
		}
		if noValue(r) {
			continue
		}
		if secretWordRe.MatchString(r.val) || secretInValue(r.val) != "" {
			return refusal{file, r.line, "secret word in an SNMP value"}
		}
		m.collectOID(r.oid)
		col := columnOf(r.oid)
		switch r.typ {
		case "IpAddress":
			if a, err := netip.ParseAddr(strings.TrimSpace(r.val)); err == nil {
				m.see(a)
				if hasPrefix(r.oid, "1.3.6.1.2.1.4.20.1.3") || hasPrefix(r.oid, "1.3.6.1.2.1.4.21.1.11") {
					if b, ok := bytesAt(r.oid, 10, 4); ok && len(r.oid) == 14 {
						if p, err := addrFrom(b).Prefix(maskLen(a.AsSlice())); err == nil {
							m.addKnown(p)
						}
					}
				}
			}
		case "OID":
			if oid, ok := parseOID(strings.TrimSpace(r.val)); ok {
				m.collectOID(oid)
			}
		case "Hex-STRING":
			if b, ok := parseHex(r.val); ok {
				if len(b) == 6 {
					m.seenMAC[string(b)] = true
				} else if col == "host" && printable(b) {
					m.addHost(string(b))
				}
			}
		case "STRING", "":
			s, _ := unquote(r.val)
			if col == "host" {
				m.addHost(s)
				continue
			}
			m.collectText(s, true, false)
		}
	}
	return nil
}

// ownAddrs lists the device's own IPv4 addresses from ipAdEntAddr.
func ownAddrs(f *snmpFile) []netip.Addr {
	var out []netip.Addr
	for _, r := range f.recs {
		if r.typ == "IpAddress" && hasPrefix(r.oid, "1.3.6.1.2.1.4.20.1.1") {
			if a, err := netip.ParseAddr(strings.TrimSpace(r.val)); err == nil {
				out = append(out, a)
			}
		}
	}
	return out
}

func sysNameOf(f *snmpFile) string {
	for _, r := range f.recs {
		if oidString(r.oid) == sysName+".0" {
			if r.typ == "STRING" {
				s, _ := unquote(r.val)
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func (m *Mapper) fakeFor(col, s string) string {
	switch col {
	case "host":
		return m.MapHost(s)
	case "sysdescr":
		k := deviceKind(s)
		m.fake("device description", s, func(int) string { return k })
		return k
	case "description":
		return m.fake("description", s, format("description %d"))
	case "contact":
		return m.fake("contact", s, format("contact-%d@example.net"))
	case "location":
		return m.fake("location", s, format("location %d"))
	case "serial":
		return m.fake("serial", s, format("SERIAL%06d"))
	case "chassis":
		return m.fake("chassis id", s, format("chassis-%d"))
	}
	return m.scrubText(s, false)
}

func (m *Mapper) scrubSNMP(f *snmpFile) {
	for _, r := range f.recs {
		r.oid = m.scrubOID(r.oid)
		if noValue(r) {
			continue
		}
		col := columnOf(r.oid)
		switch r.typ {
		case "IpAddress":
			if a, err := netip.ParseAddr(strings.TrimSpace(r.val)); err == nil {
				r.val = m.MapAddr(a).String()
			}
		case "Network Address":
			if b, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(r.val), ":", "")); err == nil && len(b) == 4 {
				r.val = hexJoin(m.MapAddr(addrFrom(b)).AsSlice(), ":", true)
			}
		case "OID":
			if oid, ok := parseOID(strings.TrimSpace(r.val)); ok {
				r.val = "." + oidString(m.scrubOID(oid))
			}
		case "Hex-STRING":
			m.scrubHex(r, col)
		case "STRING", "":
			s, quoted := unquote(r.val)
			if s == "" {
				continue
			}
			switch col {
			case "host", "sysdescr", "description", "contact", "location", "serial":
				r.val = quoteLike(m.fakeFor(col, s), quoted)
				continue
			}
			if mt, ok := parseMAC(s); ok {
				r.val = quoteLike(mt.format(m.MapMAC(mt.b)), quoted)
				continue
			}
			if col == "chassis" {
				if rr, ok := m.mapWhole(s, true); ok {
					r.val = quoteLike(rr, quoted)
				} else {
					r.val = quoteLike(m.fakeFor(col, s), quoted)
				}
				continue
			}
			r.val = quoteLike(m.scrubText(s, false), quoted)
		}
	}
}

func (m *Mapper) scrubHex(r *snmpRec, col string) {
	b, ok := parseHex(r.val)
	if !ok || len(b) == 0 {
		return
	}
	switch col {
	case "host", "sysdescr", "description", "contact", "location", "serial":
		r.typ, r.val = "STRING", `"`+m.fakeFor(col, string(b))+`"`
		return
	}
	switch {
	case len(b) == 6:
		r.val = formatHex(m.MapMAC(b), r.val)
	case len(b) == 4 && (col == "inet" || col == "chassis" || m.seenV4[addrFrom(b)]):
		r.val = formatHex(m.MapAddr(addrFrom(b)).AsSlice(), r.val)
	case len(b) == 16 && (col == "inet" || m.seenV6[addrFrom(b)]):
		r.val = formatHex(m.MapAddr(addrFrom(b)).AsSlice(), r.val)
	case col == "chassis":
		r.typ, r.val = "STRING", `"`+m.fakeFor(col, hex.EncodeToString(b))+`"`
	case printable(b):
		if s := m.scrubText(string(b), false); s != string(b) {
			r.val = formatHex([]byte(s), r.val)
		}
	}
}
