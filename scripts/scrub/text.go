package main

import (
	"encoding/hex"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

var tokenRe = regexp.MustCompile(`(?i)enx[0-9a-f]{12}` +
	`|[0-9a-f]{1,2}(?::[0-9a-f]{1,2}){5,19}` +
	`|[0-9a-f]{2}(?:-[0-9a-f]{2}){5}` +
	`|[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}(?:\d{1,3}(?:\.\d{1,3}){3})?(?:%[0-9a-z_.-]+)?(?:/\d{1,3})?` +
	`|\d{1,3}(?:\.\d{1,3}){3}(?:/\d{1,2})?`)

type macText struct {
	b      []byte
	sep    string
	upper  bool
	padded bool
}

// parseMAC accepts hardware addresses of 6 to 20 bytes written with ':' or
// '-', as ip, lldpctl and net-snmp (which drops leading zeros) print them.
func parseMAC(s string) (macText, bool) {
	sep := ":"
	if strings.Contains(s, "-") {
		sep = "-"
	}
	parts := strings.Split(s, sep)
	if len(parts) < 6 || len(parts) > 20 || strings.Contains(s, "::") {
		return macText{}, false
	}
	mt := macText{sep: sep, padded: true}
	for _, p := range parts {
		if len(p) == 0 || len(p) > 2 {
			return macText{}, false
		}
		if len(p) == 1 {
			mt.padded = false
		}
		v, err := hex.DecodeString(strings.Repeat("0", 2-len(p)) + p)
		if err != nil {
			return macText{}, false
		}
		if strings.ToUpper(p) != strings.ToLower(p) && strings.ToUpper(p) == p {
			mt.upper = true
		}
		mt.b = append(mt.b, v[0])
	}
	return mt, true
}

func (mt macText) format(b []byte) string {
	parts := make([]string, len(b))
	for i, x := range b {
		if mt.padded {
			parts[i] = fmt.Sprintf("%02x", x)
		} else {
			parts[i] = fmt.Sprintf("%x", x)
		}
		if mt.upper {
			parts[i] = strings.ToUpper(parts[i])
		}
	}
	return strings.Join(parts, mt.sep)
}

func hexJoin(b []byte, sep string, upper bool) string {
	return macText{sep: sep, upper: upper, padded: true}.format(b)
}

// mapWhole replaces s when all of it is an address, a network or a MAC.
// Dotted public IPv4 values are left alone unless public is set, since
// version strings look the same.
func (m *Mapper) mapWhole(s string, public bool) (string, bool) {
	if strings.ContainsAny(s, ":.") {
		if a, err := netip.ParseAddr(s); err == nil {
			if a.Is4() && !public && !isPrivate4(a) && !m.seenV4[a] {
				m.counts["public-looking dotted numbers left as they are"]++
				return s, true
			}
			return m.MapAddr(a).String(), true
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			if p.Addr().Is4() && !public && !isPrivate4(p.Addr()) && !m.seenV4[p.Addr()] {
				return s, true
			}
			return m.MapPrefix(p).String(), true
		}
	}
	if strings.ContainsAny(s, ":-") {
		if mt, ok := parseMAC(s); ok {
			return mt.format(m.MapMAC(mt.b)), true
		}
	}
	return s, false
}

func boundaryOK(s string, i, j int, token string) bool {
	before, after := byte(0), byte(0)
	if i > 0 {
		before = s[i-1]
	}
	if j < len(s) {
		after = s[j]
	}
	if isAlnum(before) || isAlnum(after) {
		return false
	}
	if strings.ContainsAny(token[:1], "0123456789") && before == '.' {
		return false
	}
	if after == '.' && j+1 < len(s) && s[j+1] >= '0' && s[j+1] <= '9' {
		return false
	}
	return before != ':' && after != ':'
}

// scrubText replaces addresses and known host names anywhere in s.
func (m *Mapper) scrubText(s string, public bool) string {
	if s == "" {
		return s
	}
	if r, ok := m.mapWhole(s, public); ok {
		return r
	}
	var b strings.Builder
	last := 0
	for _, ix := range tokenRe.FindAllStringIndex(s, -1) {
		i, j := ix[0], ix[1]
		tok := s[i:j]
		if !boundaryOK(s, i, j, tok) {
			continue
		}
		var r string
		if strings.HasPrefix(strings.ToLower(tok), "enx") {
			raw, _ := hex.DecodeString(tok[3:])
			r = tok[:3] + hex.EncodeToString(m.MapMAC(raw))
		} else if rr, ok := m.mapWhole(tok, false); ok {
			r = rr
		} else {
			continue
		}
		b.WriteString(s[last:i])
		b.WriteString(r)
		last = j
	}
	if last > 0 {
		b.WriteString(s[last:])
		s = b.String()
	}
	return m.replaceHosts(s)
}

// collectText records addresses in s for the second pass, so that values
// first written in one file are recognised in encoded form in another.
func (m *Mapper) collectText(s string, whole, public bool) {
	if whole {
		if a, err := netip.ParseAddr(s); err == nil {
			if public || !a.Is4() || isPrivate4(a) {
				m.see(a)
			}
			return
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			m.addKnown(p)
			if public || !p.Addr().Is4() || isPrivate4(p.Addr()) {
				m.see(p.Addr())
			}
			return
		}
		if mt, ok := parseMAC(s); ok {
			m.seenMAC[string(mt.b)] = true
			return
		}
	}
	for _, ix := range tokenRe.FindAllStringIndex(s, -1) {
		tok := s[ix[0]:ix[1]]
		if !boundaryOK(s, ix[0], ix[1], tok) {
			continue
		}
		if a, err := netip.ParseAddr(tok); err == nil && (!a.Is4() || isPrivate4(a)) {
			m.see(a)
		} else if p, err := netip.ParsePrefix(tok); err == nil && (!p.Addr().Is4() || isPrivate4(p.Addr())) {
			m.addKnown(p)
			m.see(p.Addr())
		} else if mt, ok := parseMAC(tok); ok {
			m.seenMAC[string(mt.b)] = true
		}
	}
}

var (
	secretWords   = []string{"password", "passwd", "passphrase", "psk", "privatekey", "presharedkey", "secret", "community", "authpass", "privpass"}
	secretKeyOK   = map[string]bool{"secretname": true, "secretref": true, "secretkeyref": true, "imagepullsecrets": true, "secrets": true}
	secretValueRe = []struct {
		what string
		re   *regexp.Regexp
	}{
		{"bearer token", regexp.MustCompile(`(?i)\bbearer\s+[a-z0-9._~+/=-]{8,}`)},
		{"JSON web token", regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.`)},
		{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
		{"secret assignment", regexp.MustCompile(`(?i)\b(password|passwd|passphrase|psk|private[-_ ]?key|privatekey|secret|community|authpass|privpass)\s*[=:]\s*\S`)},
	}
	secretWordRe = regexp.MustCompile(`(?i)(password|passwd|passphrase|\bpsk\b|private[-_ ]?key|secret|community|authpass|privpass)`)
)

func normKey(k string) string {
	return strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(k))
}

func isSecretKey(k string) bool {
	nk := normKey(k)
	if secretKeyOK[nk] {
		return false
	}
	for _, w := range secretWords {
		if strings.Contains(nk, w) {
			return true
		}
	}
	return false
}

func secretInValue(s string) string {
	for _, p := range secretValueRe {
		if p.re.MatchString(s) {
			return p.what
		}
	}
	return ""
}

// refusal names the file and line of something that looks like a secret,
// never the value itself.
type refusal struct {
	file string
	line int
	what string
}

func (r refusal) Error() string {
	return fmt.Sprintf("%s:%d: looks like a %s; refusing to scrub (value not shown)", r.file, r.line, r.what)
}
