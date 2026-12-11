package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sort"
	"strings"
)

// jnode keeps a JSON value with its object keys in input order, which
// encoding/json maps would lose.
type jnode struct {
	kind byte // o a s n b z
	keys []string
	vals []*jnode
	str  string
	num  json.Number
	b    bool
	line int
}

type jsonFile struct {
	values  []*jnode
	indent  string
	pretty  bool
	trailNL bool
}

func parseJSON(data []byte) (*jsonFile, error) {
	var nl []int
	for i, c := range data {
		if c == '\n' {
			nl = append(nl, i)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	lineAt := func() int { return sort.SearchInts(nl, int(dec.InputOffset())) + 1 }
	f := &jsonFile{}
	for {
		v, err := parseValue(dec, lineAt)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineAt(), err)
		}
		f.values = append(f.values, v)
	}
	trimmed := bytes.TrimRight(data, " \t\r\n")
	f.trailNL = len(trimmed) < len(data)
	if bytes.IndexByte(trimmed, '\n') >= 0 && len(f.values) == 1 {
		f.pretty = true
		for _, l := range bytes.Split(trimmed, []byte("\n"))[1:] {
			n := len(l) - len(bytes.TrimLeft(l, " \t"))
			if n > 0 && n < len(l) && (f.indent == "" || n < len(f.indent)) {
				f.indent = string(l[:n])
			}
		}
		if f.indent == "" {
			f.indent = "  "
		}
	}
	return f, nil
}

func parseValue(dec *json.Decoder, lineAt func() int) (*jnode, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	n := &jnode{line: lineAt()}
	switch v := tok.(type) {
	case json.Delim:
		if v == '{' {
			n.kind = 'o'
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				child, err := parseValue(dec, lineAt)
				if err != nil {
					return nil, err
				}
				n.keys = append(n.keys, kt.(string))
				n.vals = append(n.vals, child)
			}
		} else {
			n.kind = 'a'
			for dec.More() {
				child, err := parseValue(dec, lineAt)
				if err != nil {
					return nil, err
				}
				n.vals = append(n.vals, child)
			}
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
	case string:
		n.kind, n.str = 's', v
	case json.Number:
		n.kind, n.num = 'n', v
	case bool:
		n.kind, n.b = 'b', v
	case nil:
		n.kind = 'z'
	}
	return n, nil
}

func writeString(buf *bytes.Buffer, s string) {
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	buf.Write(bytes.TrimRight(tmp.Bytes(), "\n"))
}

func encodeNode(buf *bytes.Buffer, n *jnode) {
	switch n.kind {
	case 'o':
		buf.WriteByte('{')
		for i, k := range n.keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeString(buf, k)
			buf.WriteByte(':')
			encodeNode(buf, n.vals[i])
		}
		buf.WriteByte('}')
	case 'a':
		buf.WriteByte('[')
		for i, v := range n.vals {
			if i > 0 {
				buf.WriteByte(',')
			}
			encodeNode(buf, v)
		}
		buf.WriteByte(']')
	case 's':
		writeString(buf, n.str)
	case 'n':
		buf.WriteString(n.num.String())
	case 'b':
		fmt.Fprint(buf, n.b)
	default:
		buf.WriteString("null")
	}
}

func (f *jsonFile) encode() []byte {
	var out bytes.Buffer
	for i, v := range f.values {
		var compact bytes.Buffer
		encodeNode(&compact, v)
		if i > 0 {
			out.WriteByte('\n')
		}
		if f.pretty {
			_ = json.Indent(&out, compact.Bytes(), "", f.indent)
		} else {
			out.Write(compact.Bytes())
		}
	}
	if f.trailNL {
		out.WriteByte('\n')
	}
	return out.Bytes()
}

func (n *jnode) get(key string) *jnode {
	if n == nil || n.kind != 'o' {
		return nil
	}
	for i, k := range n.keys {
		if k == key {
			return n.vals[i]
		}
	}
	return nil
}

func (n *jnode) strOf(key string) string {
	if v := n.get(key); v != nil && v.kind == 's' {
		return v.str
	}
	return ""
}

var (
	hostKeys      = map[string]bool{"sysname": true, "hostname": true, "nodename": true, "host": true, "hosts": true, "hostnames": true}
	descKeys      = map[string]bool{"descr": true, "description": true, "sysdescr": true, "ifalias": true, "alias": true, "portdescr": true, "comment": true}
	serialKeys    = map[string]bool{"serial": true, "serialnumber": true, "serialnum": true, "asset": true, "assetid": true}
	contactKeys   = map[string]bool{"contact": true, "syscontact": true}
	locationKeys  = map[string]bool{"location": true, "syslocation": true}
	labelParents  = map[string]bool{"labels": true, "matchLabels": true, "nodeSelector": true, "selector": true}
	chassisFields = map[string]bool{"id": true, "descr": true, "mgmt-ip": true, "mgmt-iface": true, "capability": true, "name": true, "ttl": true}
	dropMetadata  = map[string]bool{"annotations": true, "managedFields": true}
	// Kubernetes sets these labels to object names or hashes in names, so
	// they are scrubbed like names to keep pointing at their objects.
	nameLabels = map[string]bool{"kubernetes.io/service-name": true, "statefulset.kubernetes.io/pod-name": true,
		"kubernetes.io/metadata.name": true, "pod-template-hash": true, "controller-revision-hash": true}
)

func versionish(nk string) bool {
	for _, w := range []string{"version", "software", "firmware", "hardware"} {
		if strings.Contains(nk, w) {
			return true
		}
	}
	return false
}

func has(path []string, s string) bool {
	for _, p := range path {
		if p == s {
			return true
		}
	}
	return false
}

func effectiveKey(path []string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] != "value" {
			return path[i]
		}
	}
	return ""
}

func last(path []string, back int) string {
	if len(path) > back {
		return path[len(path)-1-back]
	}
	return ""
}

func (m *Mapper) collectJSON(file string, n *jnode, path []string) error {
	switch n.kind {
	case 'o':
		if k := n.strOf("kind"); k == "Secret" || k == "SecretList" {
			return refusal{file, n.line, "Kubernetes Secret"}
		}
		if local, plen := n.get("local"), n.get("prefixlen"); local != nil && plen != nil && local.kind == 's' && plen.kind == 'n' {
			m.collectText(local.str+"/"+plen.num.String(), true, true)
		}
		if n.strOf("kind") == "Node" {
			m.addHost(n.get("metadata").strOf("name"))
		}
		if t := n.strOf("type"); (t == "Hostname" || t == "InternalDNS" || t == "ExternalDNS") && n.strOf("address") != "" {
			m.addHost(n.strOf("address"))
		}
		if last(path, 0) == "env" && isSecretKey(n.strOf("name")) && n.strOf("value") != "" {
			return refusal{file, n.get("value").line, "secret in an environment variable"}
		}
		for i, k := range n.keys {
			v := n.vals[i]
			if isSecretKey(k) && (v.kind == 's' && v.str != "" || v.kind == 'n') {
				return refusal{file, v.line, "secret (key " + fmt.Sprintf("%q", k) + ")"}
			}
			if last(path, 0) == "chassis" && v.kind == 'o' && !chassisFields[k] {
				m.addHost(k)
				if ip := v.get("mgmt-ip"); ip != nil {
					for _, e := range append([]*jnode{ip}, ip.vals...) {
						if a, err := netip.ParseAddr(e.str); e.kind == 's' && err == nil {
							m.addrHost[a] = k
						}
					}
				}
			}
			if last(path, 0) == "labels" && k == "kubernetes.io/hostname" && v.kind == 's' {
				m.addHost(v.str)
			}
			m.collectText(k, true, false)
			if err := m.collectJSON(file, v, append(path, k)); err != nil {
				return err
			}
		}
	case 'a':
		for _, v := range n.vals {
			if err := m.collectJSON(file, v, path); err != nil {
				return err
			}
		}
	case 's':
		if what := secretInValue(n.str); what != "" {
			return refusal{file, n.line, what}
		}
		nk := normKey(effectiveKey(path))
		if hostKeys[nk] || nk == "name" && has(path, "chassis") {
			m.addHost(n.str)
			return nil
		}
		m.collectText(n.str, true, !versionish(nk))
	}
	return nil
}

func (m *Mapper) scrubJSON(n *jnode, path []string) {
	switch n.kind {
	case 'o':
		if last(path, 0) == "metadata" {
			keys, vals := n.keys[:0:0], n.vals[:0:0]
			for i, k := range n.keys {
				if dropMetadata[k] {
					m.counts["kubernetes metadata fields dropped"]++
					continue
				}
				keys, vals = append(keys, k), append(vals, n.vals[i])
			}
			n.keys, n.vals = keys, vals
		}
		for i, k := range n.keys {
			v := n.vals[i]
			m.scrubJSON(v, append(path, k))
			switch {
			case last(path, 0) == "chassis" && v.kind == 'o' && !chassisFields[k]:
				n.keys[i] = m.MapHost(k)
			case !labelParents[last(path, 0)]:
				if r, ok := m.mapWhole(k, false); ok {
					n.keys[i] = r
					continue
				}
				fallthrough
			default:
				n.keys[i] = m.replaceHosts(k)
			}
		}
	case 'a':
		for _, v := range n.vals {
			m.scrubJSON(v, path)
		}
	case 's':
		n.str = m.scrubJSONString(path, n.str)
	}
}

func (m *Mapper) scrubJSONString(path []string, s string) string {
	if s == "" {
		return s
	}
	parent := last(path, 1)
	if labelParents[parent] || last(path, 0) == "values" && has(path, "matchExpressions") {
		if m.isHost(s) {
			return m.MapHost(s)
		}
		if nameLabels[last(path, 0)] {
			return m.scrubText(s, true)
		}
		if r, ok := m.mapWhole(s, true); ok {
			return r
		}
		return m.fake("label value", s, format("value-%d"))
	}
	if last(path, 0) == "value" && parent == "env" {
		return m.fake("environment value", s, format("value-%d"))
	}
	nk := normKey(effectiveKey(path))
	inChassis := has(path, "chassis")
	switch {
	case nk == "uid":
		return m.fake("uid", s, format("00000000-0000-4000-8000-%012d"))
	case nk == "machineid":
		return m.fake("machine id", s, format("%032x"))
	case nk == "systemuuid" || nk == "bootid":
		return m.fake("uid", s, format("00000000-0000-4000-8000-%012d"))
	case hostKeys[nk] || nk == "name" && inChassis:
		return m.MapHost(s)
	case nk == "id" && inChassis:
		if r, ok := m.mapWhole(s, true); ok {
			return r
		}
		return m.fake("chassis id", s, format("chassis-%d"))
	case descKeys[nk]:
		return m.fake("description", s, format("description %d"))
	case serialKeys[nk]:
		return m.fake("serial", s, format("SERIAL%06d"))
	case contactKeys[nk]:
		return m.fake("contact", s, format("contact-%d@example.net"))
	case locationKeys[nk] || has(path, "location"):
		return m.fake("location", s, format("location %d"))
	case versionish(nk):
		return m.scrubText(s, false)
	}
	return m.scrubText(s, true)
}
