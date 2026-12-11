package api

import (
	"net/http"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestImportSourceFromImporterHostAndKind(t *testing.T) {
	req.Verifies(t, "NETMAP-R140")

	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	link := readFile(t, "../importer/iproute2/testdata/web01-link.json")
	addr := readFile(t, "../importer/iproute2/testdata/web01-addr.json")
	netplan := readFile(t, "../importer/netplan/testdata/web01.yaml")

	upload := func(fileName, input string, fields ...formPart) importJSON {
		t.Helper()
		var imp importJSON
		parts := append([]formPart{{name: "file", fileName: fileName, value: input}}, fields...)
		c.send(multipartRequest(t, "/imports", parts...), http.StatusCreated, &imp)
		return imp
	}
	host := func(h string) formPart { return formPart{name: "host", value: h} }

	web01 := upload("ip.json", link, host("web01"))
	db01 := upload("ip.json", link, host("db01"))
	if web01.Source == db01.Source || web01.Source == "ip.json" {
		t.Errorf("same file name for web01 and db01 = sources %q and %q, want two sources, neither the file name", web01.Source, db01.Source)
	}
	if web01.Source != "importer:iproute2:web01:link" {
		t.Errorf("ip -j link of web01 = source %q, want importer:iproute2:web01:link", web01.Source)
	}

	web01Addr := upload("ip.json", addr, host("web01"))
	if web01Addr.Source == web01.Source || web01Addr.Source != "importer:iproute2:web01:addr" {
		t.Errorf("ip -j addr of web01 = source %q, want importer:iproute2:web01:addr, apart from %q of ip -j link", web01Addr.Source, web01.Source)
	}

	again := upload("other-name.json", link, host("WEB01"))
	if again.Source != web01.Source {
		t.Errorf("re-import of ip -j link for web01 under another file name = source %q, want %q as before", again.Source, web01.Source)
	}
	if np := upload("01-netcfg.yaml", netplan, host("web01")); np.Source != "importer:netplan:web01:config/01-netcfg.yaml" {
		t.Errorf("netplan of web01 = source %q, want importer:netplan:web01:config/01-netcfg.yaml", np.Source)
	}

	if named := upload("ip.json", link, host("web01"), formPart{name: "source", value: "rack7:web01"}); named.Source != "rack7:web01" {
		t.Errorf("import naming its source = source %q, want rack7:web01", named.Source)
	}
	var query importJSON
	c.send(multipartRequest(t, "/imports?source=nightly&host=web01", formPart{name: "file", fileName: "ip.json", value: link}), http.StatusCreated, &query)
	if query.Source != "nightly" {
		t.Errorf("import naming its source in the query = source %q, want nightly", query.Source)
	}

	if a, b := discoverySource([]string{"Switch-B", "a"}), discoverySource([]string{"a", "switch-b"}); a != b || a != "discovery:snmp-lldp:a,switch-b" {
		t.Errorf("discovery sources from the same seeds = %q and %q, want both discovery:snmp-lldp:a,switch-b", a, b)
	}
	if discoverySource([]string{"a"}) == discoverySource([]string{"b"}) {
		t.Error("discoveries from different seeds share their source")
	}
}
