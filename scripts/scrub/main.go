// Command scrub turns captured network data into test data that can be
// published: it replaces host names, addresses, MACs, serial numbers,
// descriptions and locations with consistent fake values.
//
//	go run ./scripts/scrub -in <raw dir> -out <dir>
//
// It reads ip -j, bpftool -j, lldpctl -f json, kubectl -o json and
// snmpwalk -On files. The same real value becomes the same fake value in
// every file of one run, so links between devices still match. Files and
// folders are renamed after the device they describe. In kubectl captures it
// also replaces the names of applications, images, versions, secrets and
// mount paths, so the output does not tell which software ran. It refuses
// input that looks like it holds a secret and writes a count of
// replacements, never a real value, to stderr. A person reviews the output before it is committed.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	in := flag.String("in", "", "folder with the captured files, one subfolder per host or device")
	out := flag.String("out", "", "folder for the scrubbed copies")
	flag.Parse()
	if *in == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*in, *out, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "scrub:", err)
		os.Exit(1)
	}
}

type input struct {
	rel  string
	json *jsonFile
	snmp *snmpFile
	ifup *ifupFile
	name string
	sys  string
	out  []byte
}

func run(inDir, outDir string, report io.Writer) error {
	absIn, err := filepath.Abs(inDir)
	if err != nil {
		return err
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	if absOut == absIn || strings.HasPrefix(absOut, absIn+string(filepath.Separator)) {
		return errors.New("the output folder must not lie inside the input folder")
	}

	var files []*input
	err = filepath.WalkDir(absIn, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", p)
		}
		rel, _ := filepath.Rel(absIn, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f := &input{rel: filepath.ToSlash(rel)}
		trimmed := strings.TrimSpace(string(data))
		switch {
		case strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "["):
			if f.json, err = parseJSON(data); err != nil {
				return fmt.Errorf("%s: %w", f.rel, err)
			}
		case isSNMP(data):
			if f.snmp, err = parseSNMP(f.rel, data); err != nil {
				return err
			}
		case isIfupdown(data):
			f.ifup = parseIfupdown(data)
		default:
			return fmt.Errorf("%s: neither JSON, snmpwalk -On output nor ifupdown interfaces; refusing to copy it unscrubbed", f.rel)
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return err
	}

	m := newMapper()
	for _, f := range files {
		if dir, _, ok := strings.Cut(f.rel, "/"); ok {
			m.addHost(dir)
		}
		if f.json != nil {
			for _, v := range f.json.values {
				if err := m.collectJSON(f.rel, v, nil); err != nil {
					return err
				}
			}
		} else if f.ifup != nil {
			if err := m.collectIfupdown(f.rel, f.ifup); err != nil {
				return err
			}
		} else {
			if err := m.collectSNMP(f.rel, f.snmp); err != nil {
				return err
			}
			f.sys = sysNameOf(f.snmp)
			for _, a := range ownAddrs(f.snmp) {
				m.addrHost[a] = f.sys
			}
		}
	}
	for _, f := range files {
		if f.json != nil {
			for _, v := range f.json.values {
				if isK8sObject(v) {
					m.walkK8s(v, nil, k8sContext{}, false)
				}
			}
		}
	}
	m.buildNameIndex()
	m.buildK8sDict()

	for _, f := range files {
		if f.json != nil {
			for _, v := range f.json.values {
				if isK8sObject(v) {
					m.walkK8s(v, nil, k8sContext{}, true)
				} else {
					m.scrubJSON(v, nil)
				}
			}
			f.out = f.json.encode()
		} else if f.ifup != nil {
			f.out = m.scrubIfupdown(f.ifup)
		} else {
			m.scrubSNMP(f.snmp)
			f.out = f.snmp.encode()
		}
	}
	if err := m.nameFiles(files); err != nil {
		return err
	}
	if m.err != nil {
		return m.err
	}
	if n := m.leaks(files); len(n) > 0 {
		return fmt.Errorf("real values still in the output (%s); nothing written", formatCounts(n))
	}

	for _, f := range files {
		p := filepath.Join(absOut, filepath.FromSlash(f.name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.out, 0o644); err != nil {
			return err
		}
	}
	m.report(report, len(files), absOut)
	return nil
}

// nameFiles renames files and folders after the device they describe: its
// sysName when the data names one; for a folder named by address, the name
// LLDP or SNMP data gives that address; otherwise the folder name, otherwise
// a neutral device number. File and folder names often carry host or room
// names.
func (m *Mapper) nameFiles(files []*input) error {
	dirNames := map[string]map[string]bool{}
	for _, f := range files {
		if dir, _, ok := strings.Cut(f.rel, "/"); ok {
			if s := f.sys; s != "" {
				if dirNames[dir] == nil {
					dirNames[dir] = map[string]bool{}
				}
				dirNames[dir][strings.ToLower(s)] = true
			}
		}
	}
	used := map[string]bool{}
	for _, f := range files {
		parts := strings.Split(f.rel, "/")
		if len(parts) == 1 {
			ext := filepath.Ext(parts[0])
			stem := strings.TrimSuffix(parts[0], ext)
			if f.sys != "" {
				stem = m.ShortHost(f.sys)
			} else {
				stem = m.fake("device", stem, format("device-%02d"))
			}
			parts[0] = stem + ext
		} else {
			if names := dirNames[parts[0]]; len(names) == 1 {
				for s := range names {
					parts[0] = m.ShortHost(s)
				}
			} else if a, err := netip.ParseAddr(parts[0]); err == nil {
				if h := m.addrHost[a]; h != "" {
					parts[0] = m.ShortHost(h)
				} else {
					parts[0] = m.fake("device", parts[0], format("device-%02d"))
				}
			} else {
				parts[0] = m.ShortHost(parts[0])
			}
			for i := 1; i < len(parts); i++ {
				parts[i] = m.scrubText(parts[i], false)
			}
		}
		name := strings.Join(parts, "/")
		for n := 2; used[strings.ToLower(name)]; n++ {
			ext := filepath.Ext(parts[len(parts)-1])
			base := strings.Join(parts, "/")
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(base, ext), n, ext)
		}
		used[strings.ToLower(name)] = true
		f.name = name
	}
	return nil
}

func boundary(c byte, kind string) bool {
	switch kind {
	case "ipv4":
		return c < '0' || c > '9'
	case "ipv6", "mac":
		return !isAlnum(c) && c != ':'
	case "env":
		return !isEnvChar(c)
	case "version":
		return !isAlnum(c) && c != '.'
	}
	return !isAlnum(c)
}

// leakKinds are checked at any length; the names from Kubernetes objects
// only from four characters on, as shorter ones are common words.
var leakKinds = map[string]bool{"ipv4": true, "ipv6": true, "mac": true, "host": true, "domain": true}

func contains(text, needle, kind string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], needle)
		if i < 0 {
			return false
		}
		i += from
		j := i + len(needle)
		if (i == 0 || boundary(text[i-1], kind)) && (j == len(text) || boundary(text[j], kind)) {
			return true
		}
		from = i + 1
	}
}

// leaks counts real addresses, MACs and host names that still occur in the
// output, as a last check of the rules above.
func (m *Mapper) leaks(files []*input) map[string]int {
	var texts []string
	for _, f := range files {
		texts = append(texts, strings.ToLower(f.name+"\n"+string(f.out)))
	}
	found := map[string]int{}
	for _, kind := range []string{"ipv4", "ipv6", "mac", "host", "domain", "k8s name", "image", "env", "mount path", "file", "version"} {
		for real := range m.reals[kind] {
			if m.fakeSet[real] || kind == "domain" && !strings.Contains(real, ".") {
				continue
			}
			if !leakKinds[kind] && len(real) < 4 {
				continue
			}
			needles := []string{real}
			if kind == "mac" {
				needles = append(needles, strings.ReplaceAll(real, ":", " "))
				if mt, ok := parseMAC(real); ok {
					needles = append(needles, macText{sep: ":"}.format(mt.b))
				}
			}
			if kind == "host" && len(real) < 3 {
				continue
			}
		next:
			for _, t := range texts {
				for _, n := range needles {
					if contains(t, n, kind) {
						found[kind]++
						break next
					}
				}
			}
		}
	}
	for _, w := range platformWords {
		for _, t := range texts {
			if contains(t, w, "host") {
				found["platform word"]++
				break
			}
		}
	}
	return found
}

func formatCounts(c map[string]int) string {
	var parts []string
	for k, v := range c {
		parts = append(parts, fmt.Sprintf("%s: %d", k, v))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func (m *Mapper) report(w io.Writer, n int, out string) {
	fmt.Fprintf(w, "scrub: wrote %d files to %s\n", n, out)
	c := map[string]int{}
	for k, v := range m.counts {
		c[k] = v
	}
	for k, v := range m.fakes {
		c[k+"s"] = len(v)
	}
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "  %-48s %d\n", k, c[k])
	}
}
