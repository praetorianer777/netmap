package main

import (
	"net/netip"
	"strconv"
	"strings"
)

// ifupFile holds an ifupdown /etc/network/interfaces file line by line.
type ifupFile struct {
	lines   []string
	trailNL bool
}

var (
	ifupStanzas = map[string]bool{"auto": true, "iface": true, "mapping": true, "source": true,
		"source-directory": true, "rename": true}
	ifupAddrKeys = map[string]bool{"address": true, "netmask": true, "gateway": true, "broadcast": true,
		"network": true, "pointopoint": true, "dns-nameservers": true, "dns-nameserver": true,
		"local": true, "endpoint": true, "remote": true}
	ifupDomainKeys = map[string]bool{"dns-search": true, "dns-domain": true}
	ifupCommands   = map[string]bool{"pre-up": true, "up": true, "post-up": true, "down": true,
		"pre-down": true, "post-down": true}
)

func isIfupdown(data []byte) bool {
	for _, l := range strings.Split(string(data), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		return ifupStanzas[f[0]] || strings.HasPrefix(f[0], "allow-")
	}
	return false
}

func parseIfupdown(data []byte) *ifupFile {
	text := string(data)
	return &ifupFile{
		lines:   strings.Split(strings.TrimRight(text, "\n"), "\n"),
		trailNL: strings.HasSuffix(text, "\n"),
	}
}

func splitIfupLine(l string) (indent, kw, rest string) {
	t := strings.TrimLeft(l, " \t")
	indent = l[:len(l)-len(t)]
	t = strings.TrimRight(t, " \t\r")
	i := strings.IndexAny(t, " \t")
	if i < 0 {
		return indent, t, ""
	}
	return indent, t[:i], strings.TrimSpace(t[i:])
}

func (m *Mapper) collectIfupdown(file string, f *ifupFile) error {
	var addr netip.Addr
	for i, l := range f.lines {
		_, kw, rest := splitIfupLine(l)
		if kw == "" || strings.HasPrefix(kw, "#") {
			continue
		}
		low := strings.ToLower(kw)
		switch {
		case strings.HasPrefix(low, "wpa-") || isSecretKey(low):
			return refusal{file, i + 1, "Wi-Fi or other secret setting"}
		case ifupCommands[low] && (secretWordRe.MatchString(rest) || secretInValue(rest) != ""):
			return refusal{file, i + 1, "secret in an interface hook command"}
		case low == "iface":
			addr = netip.Addr{}
		case low == "hostname":
			m.addHost(rest)
			continue
		case low == "address":
			if p, err := netip.ParsePrefix(rest); err == nil {
				addr = p.Addr()
			} else if a, err := netip.ParseAddr(rest); err == nil {
				addr = a
			}
		case low == "netmask" && addr.IsValid():
			n := -1
			if mask, err := netip.ParseAddr(rest); err == nil && mask.Is4() && isNetmask(mask) {
				n = maskLen(mask.AsSlice())
			} else if v, err := strconv.Atoi(rest); err == nil {
				n = v
			}
			if p, err := addr.Prefix(n); err == nil && n > 0 {
				m.addKnown(p)
			}
		}
		for _, tok := range strings.Fields(rest) {
			m.collectText(tok, true, ifupAddrKeys[low])
		}
	}
	return nil
}

// scrubIfupdown keeps keywords, interface names and options and replaces
// addresses, MACs, domains and host names. Comments are dropped: they are
// free text that may name people, places or hardware.
func (m *Mapper) scrubIfupdown(f *ifupFile) []byte {
	var out []string
	for _, l := range f.lines {
		indent, kw, rest := splitIfupLine(l)
		if strings.HasPrefix(kw, "#") {
			m.counts["ifupdown comments dropped"]++
			continue
		}
		if kw == "" {
			out = append(out, "")
			continue
		}
		low := strings.ToLower(kw)
		var r string
		switch {
		case ifupCommands[low]:
			r = m.scrubText(rest, false)
		case low == "hostname":
			r = m.MapHost(rest)
		default:
			toks := strings.Fields(rest)
			for i, tok := range toks {
				switch {
				case ifupDomainKeys[low]:
					toks[i] = m.MapDomain(tok)
				case ifupAddrKeys[low]:
					toks[i] = m.scrubText(tok, true)
				default:
					toks[i] = m.scrubText(tok, false)
				}
			}
			r = strings.Join(toks, " ")
		}
		if r == "" {
			out = append(out, indent+kw)
		} else {
			out = append(out, indent+kw+" "+r)
		}
	}
	s := strings.Join(out, "\n")
	if f.trailNL {
		s += "\n"
	}
	return []byte(s)
}
