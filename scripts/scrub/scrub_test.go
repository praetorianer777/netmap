package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

// Every fixture value below is made up for this test.
var realValues = []string{
	"router-alpha", "switch-beta", "kube-gamma", "ap-delta", "office-closet", "rack-switch",
	"192.168.77.", "C0 A8 4D", "10.77.1.1", "10.244.7.", "172.17.0.", "11.22.33.",
	"2a00:1111:2222:3377", "42.0.17.17.34.34.51.119", "fd12:3456:789a:77", "a8bb:ccff:fe00",
	"aa:bb:cc", "AA BB CC", "170.187.204", "aa:bb:cc:0:", "aabbcc", "02:42:ac:11",
	"Alpha Router OS", "Beta Switch OS", "second line of the fake", "UAP-Fake-Model",
	"noc-alpha", "Fake Lab Rack", "Fake Office Closet", "LAN Fake Floor", "Uplink to Fake ISP",
	"Port to Fake Office", "SERIAL-FAKE", "fakecorp-alpha", "Alice Fake", "Room 12", "vmbr9",
	"ap-delta.home", "kube-gamma.local", "switch-beta.lan", ".home", ".lan", ".local",
	"11111111-2222", "22222222-3333", "99999999-8888", "bbbbbbbb-cccc", "aaaaaaaa-bbbb",
	"0123456789abcdef0123456789abcdef", "fake-team-zeta", "fake-web-zeta", "env-value-fake-omega",
	"annotation-value-fake", "managedFields", "annotations",
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		files[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func dig(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

func onlyKey(v any) string {
	for k := range v.(map[string]any) {
		return k
	}
	return ""
}

func snmpValue(t *testing.T, text, oidPrefix string) string {
	t.Helper()
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, oidPrefix+" = ") || strings.HasPrefix(l, oidPrefix+".") {
			_, v, _ := strings.Cut(l, " = ")
			return v
		}
	}
	t.Fatalf("no line for %s", oidPrefix)
	return ""
}

func TestScrubKeepsRelationsAndRemovesRealValues(t *testing.T) {
	req.Verifies(t, "NETMAP-R136")
	out := filepath.Join(t.TempDir(), "out")
	var report bytes.Buffer
	if err := run("testdata/raw", out, &report); err != nil {
		t.Fatal(err)
	}
	in := readTree(t, "testdata/raw")
	got := readTree(t, out)

	for name := range got {
		parts := strings.Split(name, "/")
		parts[len(parts)-1] = strings.TrimSuffix(parts[len(parts)-1], filepath.Ext(parts[len(parts)-1]))
		for _, p := range parts {
			if strings.Contains(p, ".") {
				t.Errorf("output path %q carries a domain", name)
			}
		}
	}
	if len(got) != len(in) {
		t.Fatalf("wrote %d files for %d inputs", len(got), len(in))
	}
	all := report.String()
	for name, text := range got {
		all += name + "\n" + text
	}
	for _, v := range realValues {
		if strings.Contains(strings.ToLower(all), strings.ToLower(v)) {
			t.Errorf("output or report still contains the real value %q", v)
		}
	}

	snmpLine := regexp.MustCompile(`^\.[0-9.]+ = .*$`)
	for name, text := range got {
		if strings.HasSuffix(name, "/interfaces") {
			continue
		}
		if strings.HasSuffix(name, ".json") {
			if !json.Valid([]byte(text)) {
				t.Errorf("%s is no longer valid JSON", name)
			}
			continue
		}
		for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
			if !snmpLine.MatchString(l) {
				t.Errorf("%s: line is no snmpwalk -On line", name)
			}
		}
	}

	// Folders and files are named after the device: the sysName inside.
	router := snmpValue(t, got[findFile(t, got, "/snmpwalk.txt", "router")], ".1.3.6.1.2.1.1.5.0")
	routerName := strings.Trim(strings.TrimPrefix(router, "STRING: "), `"`)
	if _, ok := got[routerName+"/ip-addr.json"]; !ok {
		t.Errorf("router folder is not named after its sysName %q", routerName)
	}
	apFQDN := strings.TrimPrefix(snmpValue(t, got[findFile(t, got, ".snmpwalk", "access point")], ".1.3.6.1.2.1.1.5.0"), "STRING: ")
	ap, apDomain, _ := strings.Cut(apFQDN, ".")
	if apDomain != "example.net" {
		t.Errorf("fully qualified sysName became %q, want a fake host in example.net", apFQDN)
	}
	if _, ok := got[ap+".snmpwalk"]; !ok {
		t.Errorf("top-level walk is not named after its sysName %q", ap)
	}
	if v := snmpValue(t, got[ap+".snmpwalk"], ".1.3.6.1.2.1.1.1.0"); v != "STRING: access point" {
		t.Errorf("access point sysDescr = %q, want only the kind", v)
	}
	if !strings.Contains(got[ap+".snmpwalk"], "= No Such Object available on this agent at this OID") {
		t.Error("No Such Object line was not kept")
	}

	addr := decode(t, got[routerName+"/ip-addr.json"])
	link := decode(t, got[routerName+"/ip-link.json"])
	eth0MAC := dig(addr, 1, "address").(string)
	eth0IP := dig(addr, 1, "addr_info", 0, "local").(string)
	if dig(link, 0, "address") != eth0MAC {
		t.Error("eth0 MAC differs between ip addr and ip link")
	}
	if !strings.HasPrefix(eth0MAC, "02:") {
		t.Errorf("fake MAC %q is not locally administered", eth0MAC)
	}
	for _, keep := range []struct{ path []any }{
		{[]any{0, "addr_info", 0, "local"}}, {[]any{0, "addr_info", 1, "local"}},
		{[]any{1, "broadcast"}}, {[]any{0, "address"}}, {[]any{1, "ifname"}}, {[]any{2, "ifname"}}, {[]any{3, "ifname"}},
	} {
		if dig(addr, keep.path...) != dig(decode(t, in["router-alpha/ip-addr.json"]), keep.path...) {
			t.Errorf("value at %v changed but should be kept", keep.path)
		}
	}
	if dig(addr, 1, "mtu") != float64(1500) {
		t.Error("number that is no address changed")
	}

	// Subnets survive: same /24, same host part, broadcast stays broadcast.
	if !netip.MustParseAddr(eth0IP).IsPrivate() || !strings.HasSuffix(eth0IP, ".1") {
		t.Errorf("private address %q lost its kind or host part", eth0IP)
	}
	net24 := strings.TrimSuffix(eth0IP, "1")
	if b := dig(addr, 1, "addr_info", 0, "broadcast").(string); b != net24+"255" {
		t.Errorf("broadcast %q is not the broadcast of %q", b, eth0IP)
	}
	neigh := decode(t, got[routerName+"/ip-neigh.json"])
	if dst := dig(neigh, 0, "dst").(string); dst != net24+"10" {
		t.Errorf("neighbour %q left the subnet of %q", dst, eth0IP)
	}
	routes := decode(t, got[routerName+"/ip-route.json"])
	if dst := dig(routes, 2, "dst"); dst != net24+"0/24" {
		t.Errorf("route %v does not match the interface subnet", dst)
	}
	if dig(routes, 1, "dst") != "198.51.100.0/29" || dig(addr, 2, "addr_info", 0, "broadcast") != "198.51.100.7" {
		t.Error("public network does not map to an aligned documentation block")
	}
	if g := dig(addr, 1, "addr_info", 1, "local").(string); !strings.HasPrefix(g, "2001:db8:") {
		t.Errorf("global IPv6 %q not in 2001:db8::/32", g)
	}
	if u := dig(addr, 1, "addr_info", 2, "local").(string); !strings.HasPrefix(u, "fd") {
		t.Errorf("unique local IPv6 %q lost its kind", u)
	}
	if ll := dig(addr, 1, "addr_info", 3, "local"); ll != eui64(t, eth0MAC) {
		t.Errorf("link-local %v does not derive from fake MAC %s", ll, eth0MAC)
	}
	if dig(neigh, 3, "dst") != eui64(t, dig(neigh, 0, "lladdr").(string)) {
		t.Error("neighbour link-local does not follow its MAC")
	}
	if !strings.HasPrefix(dig(neigh, 4, "lladdr").(string), "02:42:") || !strings.HasSuffix(dig(neigh, 4, "dst").(string), ".0.2") {
		t.Error("docker MAC lost its link to the container address")
	}
	if dig(link, 1, "altnames", 0) != "enx"+strings.ReplaceAll(dig(link, 1, "address").(string), ":", "") {
		t.Error("enx name does not follow the fake MAC")
	}

	// Values shared between files and devices map to the same fake value.
	switchDir := strings.Split(findFile(t, got, "/lldp.json", "port5"), "/")[0]
	swLLDP := decode(t, got[switchDir+"/lldp.json"])
	chassis := dig(swLLDP, "lldp", "interface", "port5", "chassis")
	if onlyKey(chassis) != routerName {
		t.Errorf("switch sees neighbour %q, router calls itself %q", onlyKey(chassis), routerName)
	}
	if dig(chassis, routerName, "id", "value") != eth0MAC || dig(chassis, routerName, "mgmt-ip") != eth0IP {
		t.Error("LLDP neighbour MAC or management address differs from the router's own")
	}
	swSNMP := got[findFile(t, got, ".snmpwalk", `"switch"`)]
	if !strings.Contains(swSNMP, ".1.0.8802.1.1.2.1.4.2.1.3.0.5.1.1.4."+eth0IP+" =") {
		t.Error("LLDP management address index does not carry the fake router address")
	}
	if v := snmpValue(t, swSNMP, ".1.0.8802.1.1.2.1.4.1.1.5.0.5.1"); v != "Hex-STRING: "+strings.ToUpper(strings.ReplaceAll(eth0MAC, ":", " "))+" " {
		t.Errorf("LLDP remote chassis %q is not the router MAC", v)
	}
	var dec []string
	for _, h := range strings.Split(eth0MAC, ":") {
		n, _ := strconv.ParseUint(h, 16, 8)
		dec = append(dec, strconv.FormatUint(n, 10))
	}
	if !strings.Contains(swSNMP, ".1.3.6.1.2.1.17.4.3.1.1."+strings.Join(dec, ".")+" =") {
		t.Error("bridge forwarding index does not carry the fake router MAC")
	}
	routerLLDP := decode(t, got[routerName+"/lldp.json"])
	swName := strings.Trim(strings.TrimPrefix(snmpValue(t, swSNMP, ".1.3.6.1.2.1.1.5.0"), "STRING: "), `"`)
	neighbour := onlyKey(dig(routerLLDP, "lldp", "interface", "eth0", "chassis"))
	if !strings.HasPrefix(neighbour, swName+".example") || !strings.HasSuffix(neighbour, ".net") {
		t.Errorf("fully qualified LLDP neighbour became %q, want %s in a fake domain", neighbour, swName)
	}
	if switchDir != swName {
		t.Error("router's LLDP neighbour name differs from the switch's sysName or folder")
	}
	if _, ok := got[swName+".snmpwalk"]; !ok {
		t.Error("switch walk is not named after its sysName")
	}
	routerSNMP := got[routerName+"/snmpwalk.txt"]
	if !strings.Contains(routerSNMP, ".1.3.6.1.2.1.4.20.1.1."+eth0IP+" = IpAddress: "+eth0IP) {
		t.Error("ipAdEntAddr index and value do not carry the fake address")
	}
	if !strings.Contains(routerSNMP, "OID: .1.3.6.1.2.1.4.32.1.5.2.1.4."+net24+"0.24") {
		t.Error("ipAddressPrefix pointer does not carry the fake network")
	}
	if snmpValue(t, routerSNMP, ".1.3.6.1.2.1.31.1.1.1.18.2") != snmpValue(t, swSNMP, ".1.0.8802.1.1.2.1.4.1.1.8.0.5.1") {
		t.Error("the same interface description maps to different fakes")
	}

	ifup := got[routerName+"/interfaces"]
	for _, want := range []string{
		"auto vmbr0\niface vmbr0 inet static\n",
		"\thwaddress ether " + eth0MAC + "\n",
		"\taddress " + eth0IP + "/24\n",
		"\tgateway " + dig(routes, 0, "gateway").(string) + "\n",
		"\tbond-slaves eno1 eno2\n", "\tbond-mode 802.3ad\n", "\tbridge-ports bond0\n",
		"\tbridge-vids 2-4094\n", "\tmtu 9000\n", "iface vmbr0.77 inet static\n",
		"\taddress " + dig(addr, 3, "addr_info", 0, "local").(string) + "\n\tnetmask 255.255.0.0\n",
		"\taddress " + dig(addr, 1, "addr_info", 1, "local").(string) + "/64\n",
		"\tdns-nameservers " + dig(neigh, 0, "dst").(string) + " ",
		"\tdns-search example", "\thostname " + routerName + "\n",
		"\tpost-up ip route add " + dig(routes, 3, "dst").(string) + " via " + dig(neigh, 1, "dst").(string) + "\n",
	} {
		if !strings.Contains(ifup, want) {
			t.Errorf("scrubbed interfaces file lacks %q", want)
		}
	}
	if strings.Contains(ifup, "#") {
		t.Error("comments kept in the interfaces file")
	}

	k8sDir := strings.Split(findFile(t, got, "/kubectl-nodes.json", ""), "/")[0]
	nodes := decode(t, got[k8sDir+"/kubectl-nodes.json"])
	pods := decode(t, got[k8sDir+"/kubectl-pods.json"])
	node := dig(nodes, "items", 0)
	nodeName := dig(node, "metadata", "name")
	if nodeName != k8sDir || dig(pods, "items", 0, "spec", "nodeName") != nodeName ||
		dig(node, "metadata", "labels", "kubernetes.io/hostname") != nodeName {
		t.Error("node name differs between node, pod, label and folder")
	}
	if dig(node, "status", "addresses", 0, "address") != dig(pods, "items", 0, "status", "hostIP") {
		t.Error("node address differs from the pod's hostIP")
	}
	if dig(pods, "items", 0, "metadata", "labels", "app") != dig(pods, "items", 1, "spec", "selector", "app") {
		t.Error("service selector no longer matches the pod label")
	}
	if dig(node, "metadata", "annotations") != nil || dig(node, "metadata", "managedFields") != nil {
		t.Error("annotations or managedFields kept")
	}
	if _, ok := dig(node, "metadata", "labels").(map[string]any)["label-01"]; !ok {
		t.Error("label key dropped or not replaced")
	}
	podNet := dig(pods, "items", 0, "status", "podIP").(string)
	if !strings.HasPrefix(podNet, strings.TrimSuffix(dig(node, "spec", "podCIDR").(string), "0/24")) {
		t.Error("pod address left the node's pod network")
	}
	if dig(routes, 4, "dst") != dig(node, "spec", "podCIDR") || dig(routes, 4, "gateway") != dig(pods, "items", 0, "status", "hostIP") {
		t.Error("route to the pod network does not match the node")
	}

	for _, c := range []struct{ dir, file, value string }{
		{"psk", "wifi.json:3:", "fake-psk-value-123"},
		{"community", "snmp.snmpwalk:2:", "fake-community-value"},
		{"k8s-secret", "secret.json:", "ZmFrZS1zZWNyZXQtdmFsdWU="},
		{"bearer", "pod.json:7:", "fakeBearerValue12345"},
		{"env-password", "pod.json:9:", "fake-password-value"},
		{"wireguard", "wg.json:1:", "fakePrivateKeyValue"},
		{"wpa", "interfaces:3:", "fake-wpa-psk-value"},
		{"hook-password", "interfaces:4:", "fake-hook-password-value"},
	} {
		dst := filepath.Join(t.TempDir(), "out")
		var rep bytes.Buffer
		err := run(filepath.Join("testdata/secrets", c.dir), dst, &rep)
		var r refusal
		if !errors.As(err, &r) {
			t.Errorf("%s: want a refusal, got %v", c.dir, err)
			continue
		}
		if !strings.Contains(err.Error(), c.file) {
			t.Errorf("%s: %q does not name %s", c.dir, err, c.file)
		}
		if strings.Contains(err.Error()+rep.String(), c.value) {
			t.Errorf("%s: refusal prints the secret", c.dir)
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Errorf("%s: wrote output despite the refusal", c.dir)
		}
	}
}

func findFile(t *testing.T, files map[string]string, suffix, contains string) string {
	t.Helper()
	for name, text := range files {
		if strings.HasSuffix(name, suffix) && strings.Contains(text, contains) && (suffix != ".snmpwalk" || !strings.Contains(name, "/")) {
			return name
		}
	}
	t.Fatalf("no output file *%s containing %q", suffix, contains)
	return ""
}

func eui64(t *testing.T, mac string) string {
	t.Helper()
	hw, err := net.ParseMAC(mac)
	if err != nil {
		t.Fatal(err)
	}
	b := [16]byte{0: 0xfe, 1: 0x80, 8: hw[0] ^ 2, 9: hw[1], 10: hw[2], 11: 0xff, 12: 0xfe, 13: hw[3], 14: hw[4], 15: hw[5]}
	return netip.AddrFrom16(b).String()
}
