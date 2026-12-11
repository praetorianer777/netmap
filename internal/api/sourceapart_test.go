package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestImportSourceKeepsNetworksFamiliesAndFilesApart(t *testing.T) {
	req.Verifies(t, "NETMAP-R143")

	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	addr := readFile(t, "../importer/iproute2/testdata/web01-addr.json")
	netplan := readFile(t, "../importer/netplan/testdata/web01.yaml")
	const interfaces = "auto eth0\niface eth0 inet static\n    address 10.0.0.21/24\n"
	const interfacesD = "auto eth1\niface eth1 inet static\n    address 10.0.1.21/24\n"

	only := func(family string) string {
		t.Helper()
		var entries []map[string]any
		if err := json.Unmarshal([]byte(addr), &entries); err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			var kept []any
			for _, a := range e["addr_info"].([]any) {
				if a.(map[string]any)["family"] == family {
					kept = append(kept, a)
				}
			}
			e["addr_info"] = kept
		}
		b, err := json.Marshal(entries)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	stage := func(r *http.Request) string {
		t.Helper()
		var imp importJSON
		c.send(r, http.StatusCreated, &imp)
		return imp.Source
	}
	upload := func(path, fileName, input string, fields ...formPart) string {
		t.Helper()
		return stage(multipartRequest(t, path, append([]formPart{{name: "file", fileName: fileName, value: input}}, fields...)...))
	}

	siteA := upload("/imports?host=web01&network=site-a", "addr.json", addr)
	siteB := upload("/imports?host=web01", "addr.json", addr, formPart{name: "network", value: "site-b"})
	plain := upload("/imports?host=web01", "addr.json", addr)
	named := upload("/imports?host=web01&network=default", "addr.json", addr)
	if siteA != "importer:iproute2:web01:addr:site-a" || siteB != "importer:iproute2:web01:addr:site-b" {
		t.Errorf("ip -j addr of web01 into site-a and site-b = sources %q and %q, want each with its network", siteA, siteB)
	}
	if plain != "importer:iproute2:web01:addr" || named != plain {
		t.Errorf("ip -j addr of web01 without a network and into default = sources %q and %q, want both importer:iproute2:web01:addr", plain, named)
	}

	v4 := upload("/imports?host=web01", "addr.json", only("inet"))
	v6 := upload("/imports?host=web01", "addr.json", only("inet6"))
	if v4 != "importer:iproute2:web01:addr4" || v6 != "importer:iproute2:web01:addr6" {
		t.Errorf("ip -j -4 addr and ip -j -6 addr of web01 = sources %q and %q, want importer:iproute2:web01:addr4 and :addr6", v4, v6)
	}

	first := upload("/imports?host=web01", "01-netcfg.yaml", netplan)
	second := upload("/imports?host=web01", "/etc/netplan/50-cloud-init.yaml", netplan)
	again := upload("/imports?host=WEB01", "01-netcfg.yaml", netplan)
	if first != "importer:netplan:web01:config/01-netcfg.yaml" || second != "importer:netplan:web01:config/50-cloud-init.yaml" || again != first {
		t.Errorf("two netplan files of web01 and the first again = sources %q, %q and %q, want one per file name", first, second, again)
	}
	if other := upload("/imports?host=db01", "01-netcfg.yaml", netplan); other == first {
		t.Errorf("netplan files of web01 and db01 with the same name share the source %q", other)
	}
	if pasted := stage(urlencodedRequest("/imports", url.Values{"text": {netplan}, "host": {"web01"}})); pasted != "importer:netplan:web01:config" {
		t.Errorf("pasted netplan of web01 = source %q, want importer:netplan:web01:config", pasted)
	}
	if byName := stage(urlencodedRequest("/imports", url.Values{"text": {netplan}, "host": {"web01"}, "name": {"01-netcfg.yaml"}})); byName != first {
		t.Errorf("pasted netplan named 01-netcfg.yaml = source %q, want %q as uploaded", byName, first)
	}

	main := upload("/imports?host=web01", "interfaces", interfaces)
	extra := upload("/imports?host=web01", "eth1.cfg", interfacesD)
	if main != "importer:ifupdown:web01:interfaces/interfaces" || extra != "importer:ifupdown:web01:interfaces/eth1.cfg" {
		t.Errorf("interfaces and interfaces.d/eth1.cfg of web01 = sources %q and %q, want one per file name", main, extra)
	}

	if ip := upload("/imports?host=web01", "other-name.json", addr); ip != plain {
		t.Errorf("ip -j addr under another file name = source %q, want %q: the file name counts only for configuration files", ip, plain)
	}
}
