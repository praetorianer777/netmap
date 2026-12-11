package main

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

func prefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

var (
	v4Keep = prefixes("0.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4",
		"192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24")
	v4Private = prefixes("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10")
	// All RFC 1918 space maps into 10.0.0.0/8: the smaller blocks get fixed
	// regions that 10.0.0.0/8 itself routes around, so a fake never lands on
	// a real address of a crowded block such as Docker's 172.16.0.0/12.
	v4Out = map[netip.Prefix]netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"):     netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"):  netip.MustParsePrefix("10.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"): netip.MustParsePrefix("10.168.0.0/16"),
		netip.MustParsePrefix("100.64.0.0/10"):  netip.MustParsePrefix("100.64.0.0/10"),
	}
	v4Reserved = prefixes("10.16.0.0/12", "10.168.0.0/16")
	publicPool = prefixes("198.51.100.0/24", "203.0.113.0/24", "192.0.2.0/24")

	v6Keep      = prefixes("::/128", "::1/128", "ff00::/8", "2001:db8::/32")
	v6ULA       = prefixes("fc00::/8", "fd00::/8")
	v6LinkLocal = netip.MustParsePrefix("fe80::/10")
	v6Global    = netip.MustParsePrefix("::/0")
	v6Doc       = netip.MustParsePrefix("2001:db8::/32")
)

func inAny(ps []netip.Prefix, a netip.Addr) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// isNetmask reports a contiguous IPv4 netmask such as 255.255.255.0; masks
// carry no identity and must stay as they are.
func isNetmask(a netip.Addr) bool {
	if !a.Is4() {
		return false
	}
	b := a.As4()
	v := binary.BigEndian.Uint32(b[:])
	return b[0] >= 128 && v|(v-1) == ^uint32(0) || v == ^uint32(0)
}

func bitOf(b []byte, i int) byte { return b[i/8] >> (7 - i%8) & 1 }

func setBit(b []byte, i int, v byte) {
	m := byte(1) << (7 - i%8)
	if v == 1 {
		b[i/8] |= m
	} else {
		b[i/8] &^= m
	}
}

func addrFrom(b []byte) netip.Addr {
	a, _ := netip.AddrFromSlice(b)
	return a
}

// splice takes the bits before l from net and the rest from host.
func splice(net, host netip.Addr, l int) netip.Addr {
	n, h := net.AsSlice(), host.AsSlice()
	for i := l; i < len(n)*8; i++ {
		setBit(n, i, bitOf(h, i))
	}
	return addrFrom(n)
}

// The first child of a node seen gets this bit pattern, the second its
// complement, so the fake prefixes do not start at zero and rarely equal
// a real one.
func patternBit(i int) byte { return byte(0x5c>>(7-i%8)) & 1 }

// tree maps prefixes of one address class so that the mapping preserves
// prefixes: addresses that share n leading bits still share n bits. Child
// bits are handed out in the order prefixes are first seen, so the fake
// values carry no bits of the real ones.
type tree struct {
	out    netip.Prefix
	merged int
	skip   []netip.Prefix
	fwd    map[netip.Prefix]netip.Prefix
	owner  map[netip.Prefix]netip.Prefix
}

func newTree(in, out netip.Prefix) *tree {
	return &tree{out: out, merged: max(in.Bits(), out.Bits()),
		fwd: map[netip.Prefix]netip.Prefix{}, owner: map[netip.Prefix]netip.Prefix{}}
}

func (t *tree) reserved(c netip.Prefix) bool {
	for _, r := range t.skip {
		if r.Bits() <= c.Bits() && r.Contains(c.Addr()) {
			return true
		}
	}
	return false
}

func (t *tree) get(p netip.Prefix) (netip.Prefix, error) {
	p = p.Masked()
	if p.Bits() <= t.merged {
		return netip.PrefixFrom(t.out.Addr(), min(p.Bits(), t.out.Bits())).Masked(), nil
	}
	if q, ok := t.fwd[p]; ok {
		return q, nil
	}
	parent, err := t.get(netip.PrefixFrom(p.Addr(), p.Bits()-1))
	if err != nil {
		return parent, err
	}
	i := p.Bits() - 1
	pref := patternBit(i)
	for _, b := range []byte{pref, 1 - pref} {
		raw := parent.Addr().AsSlice()
		setBit(raw, i, b)
		c := netip.PrefixFrom(addrFrom(raw), p.Bits())
		if _, taken := t.owner[c]; !taken && !t.reserved(c) {
			t.owner[c] = p
			t.fwd[p] = c
			return c, nil
		}
	}
	return p, fmt.Errorf("more real networks than fake room at prefix length %d", p.Bits())
}

// Mapper holds every replacement of one run, so the same real value always
// gets the same fake value in all files.
type Mapper struct {
	v4Known, v6Known []netip.Prefix
	seenV4, seenV6   map[netip.Addr]bool
	seenMAC          map[string]bool
	hosts            map[string]bool
	addrHost         map[netip.Addr]string
	domains          map[string]bool
	nameLens         []int
	k8sFull          map[string]string
	k8sDict          map[string]dictEntry
	k8sLens          []int

	trees     map[netip.Prefix]*tree
	addrs     map[netip.Addr]netip.Addr
	addrOwner map[netip.Addr]netip.Addr
	pubNext   int
	pubBlocks map[netip.Prefix]netip.Addr
	iids      map[[8]byte][8]byte
	iidNext   uint64
	macs      map[string][]byte
	macOwner  map[string]string
	macNext   uint64
	fakes     map[string]map[string]string
	fakeSet   map[string]bool
	reals     map[string]map[string]bool
	counts    map[string]int
	err       error
}

func newMapper() *Mapper {
	return &Mapper{
		seenV4: map[netip.Addr]bool{}, seenV6: map[netip.Addr]bool{}, seenMAC: map[string]bool{},
		hosts: map[string]bool{}, domains: map[string]bool{}, k8sFull: map[string]string{}, addrHost: map[netip.Addr]string{}, trees: map[netip.Prefix]*tree{},
		pubBlocks: map[netip.Prefix]netip.Addr{},
		addrs:     map[netip.Addr]netip.Addr{}, addrOwner: map[netip.Addr]netip.Addr{},
		iids: map[[8]byte][8]byte{}, macs: map[string][]byte{}, macOwner: map[string]string{},
		fakes: map[string]map[string]string{}, fakeSet: map[string]bool{},
		reals: map[string]map[string]bool{}, counts: map[string]int{},
	}
}

func (m *Mapper) fail(err error) {
	if m.err == nil {
		m.err = err
	}
}

func (m *Mapper) noteReal(kind, real, fake string) {
	r, f := strings.ToLower(real), strings.ToLower(fake)
	if r == f {
		return
	}
	if m.reals[kind] == nil {
		m.reals[kind] = map[string]bool{}
	}
	m.reals[kind][r] = true
	m.fakeSet[f] = true
}

// fake returns the consistent replacement of real within kind, naming the
// n-th distinct value with name(n).
func (m *Mapper) fake(kind, real string, name func(int) string) string {
	key := strings.ToLower(real)
	if m.fakes[kind] == nil {
		m.fakes[kind] = map[string]string{}
	}
	if f, ok := m.fakes[kind][key]; ok {
		return f
	}
	f := name(len(m.fakes[kind]) + 1)
	m.fakes[kind][key] = f
	m.noteReal(kind, real, f)
	return f
}

func format(f string) func(int) string { return func(n int) string { return fmt.Sprintf(f, n) } }

func (m *Mapper) addKnown(p netip.Prefix) {
	p = p.Masked()
	if p.Addr().Is4() {
		m.v4Known = append(m.v4Known, p)
	} else if !p.Addr().Is4In6() {
		m.v6Known = append(m.v6Known, p)
	}
}

func (m *Mapper) see(a netip.Addr) {
	a = a.WithZone("")
	if a.Is4() {
		m.seenV4[a] = true
	} else {
		m.seenV6[a] = true
	}
}

func (m *Mapper) tree(in, out netip.Prefix) *tree {
	t, ok := m.trees[in]
	if !ok {
		t = newTree(in, out)
		if in == out && in.Addr().Is4() {
			for _, r := range v4Reserved {
				if in.Contains(r.Addr()) && in != r {
					t.skip = append(t.skip, r)
				}
			}
		}
		m.trees[in] = t
	}
	return t
}

func netLen(a netip.Addr, classBits, maxBits, def int, known []netip.Prefix) int {
	best := -1
	for _, p := range known {
		if p.Bits() > classBits && p.Bits() <= maxBits && p.Bits() > best && p.Contains(a) {
			best = p.Bits()
		}
	}
	if best < 0 {
		return max(def, classBits)
	}
	return best
}

// treeClass returns the prefix-preserving class of a, if it has one.
func treeClass(a netip.Addr) (in, out netip.Prefix, ok bool) {
	if a.Is4() {
		for _, c := range v4Private {
			if c.Contains(a) {
				return c, v4Out[c], true
			}
		}
		return in, out, false
	}
	if inAny(v6Keep, a) || v6LinkLocal.Contains(a) || a.Is4In6() {
		return in, out, false
	}
	for _, c := range v6ULA {
		if c.Contains(a) {
			return c, c, true
		}
	}
	return v6Global, v6Doc, true
}

func isPrivate4(a netip.Addr) bool { return a.Is4() && inAny(v4Private, a) }

func keeps(a netip.Addr) bool {
	if a.Is4() {
		return inAny(v4Keep, a) || isNetmask(a)
	}
	return inAny(v6Keep, a)
}

// MapAddr returns the fake address of a, keeping its zone.
func (m *Mapper) MapAddr(a netip.Addr) netip.Addr {
	zone := a.Zone()
	a = a.WithZone("")
	r, ok := m.addrs[a]
	if !ok {
		if a.Is4() {
			r = m.mapV4(a)
		} else {
			r = m.mapV6(a)
		}
		if o, taken := m.addrOwner[r]; taken && o != a {
			m.fail(fmt.Errorf("two real addresses map to one fake address; report this as a bug"))
		}
		m.addrOwner[r] = a
		m.addrs[a] = r
		kind := "ipv6"
		if a.Is4() {
			kind = "ipv4"
		}
		if r != a {
			m.counts[kind]++
		}
		m.noteReal(kind, a.String(), r.String())
	}
	return r.WithZone(zone)
}

func (m *Mapper) mapV4(a netip.Addr) netip.Addr {
	if keeps(a) {
		return a
	}
	if in, out, ok := treeClass(a); ok {
		l := netLen(a, in.Bits(), 30, 24, m.v4Known)
		net, err := m.tree(in, out).get(netip.PrefixFrom(a, l))
		if err != nil {
			m.fail(err)
			return a
		}
		return splice(net.Addr(), a, l)
	}
	l := netLen(a, 23, 30, 32, m.v4Known)
	if l == 32 {
		c, ok := m.pubAlloc(1)
		if !ok {
			return a
		}
		return c
	}
	base := m.pubBlock(netip.PrefixFrom(a, l).Masked())
	return splice(base, a, l)
}

// pubBlock gives a public network an aligned block of the same size in the
// documentation ranges, so its addresses keep their host part.
func (m *Mapper) pubBlock(p netip.Prefix) netip.Addr {
	if b, ok := m.pubBlocks[p]; ok {
		return b
	}
	b, ok := m.pubAlloc(1 << (32 - p.Bits()))
	if !ok {
		return p.Addr()
	}
	m.pubBlocks[p] = b
	return b
}

func (m *Mapper) pubAlloc(size int) (netip.Addr, bool) {
	for {
		m.pubNext = (m.pubNext + size - 1) / size * size
		if m.pubNext+size > len(publicPool)*256 {
			m.fail(fmt.Errorf("more public IPv4 addresses than the documentation ranges hold"))
			return netip.Addr{}, false
		}
		pos := m.pubNext
		m.pubNext += size
		if size == 1 && (pos%256 == 0 || pos%256 == 255) {
			continue
		}
		b := publicPool[pos/256].Addr().As4()
		b[3] = byte(pos % 256)
		c := netip.AddrFrom4(b)
		if _, taken := m.addrOwner[c]; taken || m.seenV4[c] {
			continue
		}
		return c, true
	}
}

func (m *Mapper) mapV6(a netip.Addr) netip.Addr {
	if a.Is4In6() {
		return netip.AddrFrom16(m.MapAddr(a.Unmap()).As16())
	}
	if keeps(a) {
		return a
	}
	net := a
	if in, out, ok := treeClass(a); ok {
		l := netLen(a, in.Bits(), 64, 64, m.v6Known)
		p, err := m.tree(in, out).get(netip.PrefixFrom(a, l))
		if err != nil {
			m.fail(err)
			return a
		}
		net = splice(p.Addr(), a, l)
	}
	b := net.As16()
	var iid [8]byte
	src := a.As16()
	copy(iid[:], src[8:])
	f := m.mapIID(iid)
	copy(b[8:], f[:])
	return netip.AddrFrom16(b)
}

// MapPrefix maps a network written as address/length. A network address
// maps to the fake network, so routes and interface subnets still match.
func (m *Mapper) MapPrefix(p netip.Prefix) netip.Prefix {
	a := p.Addr()
	if p.Bits() == 0 || keeps(a) {
		return p
	}
	maxBits := 64
	if a.Is4() {
		maxBits = 30
	}
	if p.Masked().Addr() == a && p.Bits() <= maxBits {
		if in, out, ok := treeClass(a); ok {
			q, err := m.tree(in, out).get(p)
			if err != nil {
				m.fail(err)
				return p
			}
			kind := "ipv6"
			if a.Is4() {
				kind = "ipv4"
			}
			m.noteReal(kind, a.String(), q.Addr().String())
			return q
		}
		if a.Is4() && p.Bits() >= 24 {
			b := m.pubBlock(p)
			m.noteReal("ipv4", a.String(), b.String())
			return netip.PrefixFrom(b, p.Bits())
		}
	}
	return netip.PrefixFrom(m.MapAddr(a), p.Bits())
}

func (m *Mapper) mapIID(iid [8]byte) [8]byte {
	if iid[0]|iid[1]|iid[2]|iid[3]|iid[4]|iid[5] == 0 {
		return iid
	}
	if r, ok := m.iids[iid]; ok {
		return r
	}
	var r [8]byte
	if iid[3] == 0xff && iid[4] == 0xfe {
		f := m.MapMAC([]byte{iid[0] ^ 2, iid[1], iid[2], iid[5], iid[6], iid[7]})
		r = [8]byte{f[0] ^ 2, f[1], f[2], 0xff, 0xfe, f[3], f[4], f[5]}
	} else {
		m.iidNext++
		binary.BigEndian.PutUint64(r[:], 0xd0c0<<48|m.iidNext)
		m.counts["ipv6 interface ids"]++
	}
	m.iids[iid] = r
	return r
}

func allBytes(b []byte, v byte) bool {
	for _, x := range b {
		if x != v {
			return false
		}
	}
	return true
}

// MapMAC returns a locally administered fake for a unicast hardware address.
// Docker derives container MACs (02:42:…) from the IPv4 address; those keep
// that link with the fake address.
func (m *Mapper) MapMAC(b []byte) []byte {
	if len(b) == 0 || allBytes(b, 0) || allBytes(b, 0xff) || b[0]&1 == 1 {
		return b
	}
	k := string(b)
	if r, ok := m.macs[k]; ok {
		return r
	}
	var r []byte
	if len(b) == 6 && b[0] == 2 && b[1] == 0x42 {
		if v4 := netip.AddrFrom4([4]byte(b[2:6])); isPrivate4(v4) {
			f := m.MapAddr(v4).As4()
			r = append([]byte{2, 0x42}, f[:]...)
		}
	}
	if r == nil {
		m.macNext++
		r = make([]byte, len(b))
		r[0] = 2
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], m.macNext)
		copy(r[max(1, len(r)-5):], n[3:])
	}
	if o, ok := m.macOwner[string(r)]; ok && o != k {
		m.fail(fmt.Errorf("two real MAC addresses map to one fake; report this as a bug"))
	}
	m.macOwner[string(r)] = k
	m.macs[k] = r
	m.counts["mac addresses"]++
	m.noteReal("mac", hexJoin(b, ":", false), hexJoin(r, ":", false))
	return r
}

// MapHost replaces a host name; a domain after the first label gets its own
// fake so hosts of one domain stay together.
func (m *Mapper) MapHost(s string) string {
	t := strings.TrimSuffix(s, ".")
	low := strings.ToLower(t)
	if low == "" || low == "localhost" {
		return s
	}
	if a, err := netip.ParseAddr(t); err == nil {
		return m.MapAddr(a).String()
	}
	if m.domains[low] {
		out := m.MapDomain(low)
		if len(t) < len(s) {
			out += "."
		}
		return out
	}
	label, domain, _ := strings.Cut(low, ".")
	out := label
	if label != "*" {
		out = m.fake("host", label, format("host-%02d"))
	}
	if domain != "" {
		out += "." + m.MapDomain(domain)
	}
	if len(t) < len(s) {
		out += "."
	}
	m.noteReal("host", low, out)
	return out
}

// MapDomain replaces a DNS domain with example.net, example-2.net and so on.
// Even suffixes like .local or .home go: a set of them hints at the network.
func (m *Mapper) MapDomain(d string) string {
	d = strings.ToLower(strings.TrimSuffix(d, "."))
	if d == "" {
		return d
	}
	return m.fake("domain", d, func(n int) string {
		if n == 1 {
			return "example.net"
		}
		return fmt.Sprintf("example-%d.net", n)
	})
}

// ShortHost is the fake host without a domain, for file and folder names.
func (m *Mapper) ShortHost(s string) string {
	h, _, _ := strings.Cut(m.MapHost(s), ".")
	return h
}

func (m *Mapper) addHost(s string) {
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	s = strings.TrimPrefix(s, "*.")
	if s == "" || s == "localhost" || s == "*" {
		return
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return
	}
	m.hosts[s] = true
	if label, domain, ok := strings.Cut(s, "."); ok {
		m.hosts[label] = true
		if strings.Contains(domain, ".") {
			m.domains[domain] = true
		}
	}
}

func (m *Mapper) isHost(s string) bool { return m.hosts[strings.ToLower(strings.TrimSuffix(s, "."))] }

// buildNameIndex prepares replaceHosts. Domains are only searched for when
// they have two labels or more: a bare suffix such as lan or local is a
// common word in other text.
func (m *Mapper) buildNameIndex() {
	lens := map[int]bool{}
	for h := range m.hosts {
		if len(h) >= 3 {
			lens[len(h)] = true
		}
	}
	for d := range m.domains {
		lens[len(d)] = true
	}
	m.nameLens = m.nameLens[:0]
	for l := range lens {
		m.nameLens = append(m.nameLens, l)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(m.nameLens)))
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// replaceHosts replaces every known host name and domain that stands as a
// whole token in s, such as the node name inside an object name like
// <node>-web. At each token start the longest known name wins, and a name
// that does not end at a token boundary leaves room for a shorter one.
func (m *Mapper) replaceHosts(s string) string {
	if len(m.nameLens) == 0 {
		return s
	}
	low := asciiLower(s)
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); i++ {
		if !isAlnum(s[i]) || i > 0 && isAlnum(s[i-1]) {
			continue
		}
		for _, l := range m.nameLens {
			j := i + l
			if j > len(s) || j < len(s) && isAlnum(s[j]) {
				continue
			}
			var r string
			switch name := low[i:j]; {
			case m.domains[name]:
				r = m.MapDomain(name)
			case len(name) >= 3 && m.hosts[name]:
				r = m.MapHost(name)
			default:
				continue
			}
			b.WriteString(s[last:i])
			b.WriteString(r)
			last = j
			i = j - 1
			break
		}
	}
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}
