package api

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

type formPart struct {
	name, fileName, value string
}

func multipartRequest(t *testing.T, path string, parts ...formPart) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, p := range parts {
		var fw io.Writer
		var err error
		if p.fileName != "" {
			fw, err = mw.CreateFormFile(p.name, p.fileName)
		} else {
			fw, err = mw.CreateFormField(p.name)
		}
		if err == nil {
			_, err = io.WriteString(fw, p.value)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, Prefix+path, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	return r
}

func urlencodedRequest(path string, form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, Prefix+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func TestImportFromPasteAndUpload(t *testing.T) {
	req.Verifies(t, "NETMAP-R19")

	c := client{t: t, s: newTestServer(t), doc: openAPIDoc(t)}
	netplanSample := readFile(t, "../importer/netplan/testdata/web01.yaml")
	linkSample := readFile(t, "../importer/iproute2/testdata/web01-link.json")
	addrSample := readFile(t, "../importer/iproute2/testdata/web01-addr.json")

	confirm := func(imp importJSON) {
		t.Helper()
		var before, after graphJSON
		c.do(http.MethodGet, "/graph", "", http.StatusOK, &before)
		c.do(http.MethodPost, "/imports/"+imp.ID+"/confirm", "", http.StatusNoContent, nil)
		c.do(http.MethodGet, "/graph", "", http.StatusOK, &after)
		if len(after.Nodes) <= len(before.Nodes) {
			t.Errorf("graph holds %d nodes after confirming %s from %s, want more than %d", len(after.Nodes), imp.Importer, imp.Source, len(before.Nodes))
		}
	}

	var pasted importJSON
	c.send(urlencodedRequest("/imports", url.Values{"text": {netplanSample}, "source": {"netplan:web01"}, "host": {"web01"}}), http.StatusCreated, &pasted)
	if pasted.Importer != "netplan" || pasted.Source != "netplan:web01" || len(pasted.Preview.Nodes) == 0 {
		t.Errorf("pasted netplan = importer %q source %q, %d preview nodes; want netplan from netplan:web01 with a preview", pasted.Importer, pasted.Source, len(pasted.Preview.Nodes))
	}
	var g graphJSON
	c.do(http.MethodGet, "/graph", "", http.StatusOK, &g)
	if len(g.Nodes) != 0 {
		t.Fatalf("graph holds %d nodes before confirming, want none", len(g.Nodes))
	}
	confirm(pasted)

	var uploaded importJSON
	c.send(multipartRequest(t, "/imports", formPart{name: "file", fileName: "web01-link.json", value: linkSample}, formPart{name: "host", value: "web01"}), http.StatusCreated, &uploaded)
	if uploaded.Importer != "iproute2" || uploaded.Source != "importer:iproute2:web01:link" {
		t.Errorf("uploaded file = importer %q source %q, want detected iproute2 with the source importer:iproute2:web01:link", uploaded.Importer, uploaded.Source)
	}
	confirm(uploaded)

	var named importJSON
	c.send(multipartRequest(t, "/imports?format=netplan&source=ignored&host=ignored",
		formPart{name: "format", value: "iproute2"},
		formPart{name: "file", fileName: "addr.json", value: addrSample},
		formPart{name: "source", value: "iproute2:db01"},
		formPart{name: "host", value: "db01"},
	), http.StatusCreated, &named)
	if named.Importer != "iproute2" || named.Source != "iproute2:db01" {
		t.Errorf("upload with form fields = importer %q source %q, want the form's iproute2 and iproute2:db01 over the query", named.Importer, named.Source)
	}
	var again importJSON
	c.do(http.MethodGet, "/imports/"+named.ID, "", http.StatusOK, &again)
	if !jsonEqual(t, again, named) {
		t.Errorf("GET imports/{id} = %+v, want %+v", again, named)
	}
	confirm(named)

	var multipartText importJSON
	c.send(multipartRequest(t, "/imports?source=netplan:web02&host=web02", formPart{name: "text", value: netplanSample}), http.StatusCreated, &multipartText)
	if multipartText.Importer != "netplan" || multipartText.Source != "netplan:web02" {
		t.Errorf("multipart text = importer %q source %q, want netplan from the query source netplan:web02", multipartText.Importer, multipartText.Source)
	}
	confirm(multipartText)

	var plain importJSON
	r := httptest.NewRequest(http.MethodPost, Prefix+"/imports?source=netplan:web03&host=web03", strings.NewReader("text="+netplanSample))
	r.Header.Set("Content-Type", "text/plain")
	c.send(r, http.StatusBadRequest, nil)
	r = httptest.NewRequest(http.MethodPost, Prefix+"/imports?source=netplan:web03&host=web03", strings.NewReader(netplanSample))
	r.Header.Set("Content-Type", "text/plain; charset=utf-8")
	c.send(r, http.StatusCreated, &plain)
	if plain.Importer != "netplan" {
		t.Errorf("text/plain body = importer %q, want netplan read from the raw body", plain.Importer)
	}

	big := strings.Repeat("x", MaxBodyBytes)
	for _, tc := range []struct {
		name   string
		r      *http.Request
		status int
	}{
		{"urlencoded without text", urlencodedRequest("/imports", url.Values{"format": {"netplan"}}), http.StatusBadRequest},
		{"urlencoded with file and text", urlencodedRequest("/imports", url.Values{"text": {netplanSample}, "file": {netplanSample}}), http.StatusBadRequest},
		{"urlencoded blank text", urlencodedRequest("/imports", url.Values{"text": {" \n\t"}}), http.StatusBadRequest},
		{"multipart without input", multipartRequest(t, "/imports", formPart{name: "format", value: "netplan"}), http.StatusBadRequest},
		{"multipart with file and text", multipartRequest(t, "/imports",
			formPart{name: "file", fileName: "web01.yaml", value: netplanSample},
			formPart{name: "text", value: netplanSample}), http.StatusBadRequest},
		{"multipart with two files", multipartRequest(t, "/imports",
			formPart{name: "file", fileName: "a.yaml", value: netplanSample},
			formPart{name: "file", fileName: "b.yaml", value: netplanSample}), http.StatusBadRequest},
		{"multipart empty file", multipartRequest(t, "/imports", formPart{name: "file", fileName: "empty.yaml"}), http.StatusBadRequest},
		{"multipart invalid input", multipartRequest(t, "/imports?format=netplan", formPart{name: "file", fileName: "bad.yaml", value: "network: ["}), http.StatusBadRequest},
		{"multipart unknown format", multipartRequest(t, "/imports", formPart{name: "format", value: "nope"}, formPart{name: "text", value: netplanSample}), http.StatusBadRequest},
		{"multipart oversized file", multipartRequest(t, "/imports?format=netplan", formPart{name: "file", fileName: "big.yaml", value: big}), http.StatusRequestEntityTooLarge},
		{"urlencoded oversized text", urlencodedRequest("/imports?format=netplan", url.Values{"text": {big}}), http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := client{t: t, s: c.s, doc: c.doc}
			var e errorJSON
			c.send(tc.r, tc.status, &e)
			if e.Error == "" {
				t.Error("error response without message")
			}
		})
	}
}
