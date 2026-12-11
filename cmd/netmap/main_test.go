package main

import (
	"bufio"
	"context"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/store"
	"github.com/praetorianer777/netmap/internal/types"
	"github.com/praetorianer777/netmap/web"
)

func TestSingleBinaryServesUI(t *testing.T) {
	req.Verifies(t, "NETMAP-R36")

	want, err := fs.ReadFile(web.FS(), "index.html")
	if err != nil {
		t.Fatalf("embedded index.html: %v", err)
	}
	rec := httptest.NewRecorder()
	newTestServer(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("GET / Content-Type = %q, want text/html", ct)
	}
	if got := rec.Body.String(); got != string(want) {
		t.Errorf("GET / body differs from embedded index.html:\n%s", got)
	}
}

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestServer(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("GET /healthz = %d %q, want 200 \"ok\\n\"", rec.Code, rec.Body.String())
	}
}

func TestDefaultListenAddressIsLoopback(t *testing.T) {
	req.Verifies(t, "NETMAP-R80")

	for _, args := range [][]string{nil, {"--listen", ""}, {"--listen="}} {
		cfg, err := parseFlags(args, io.Discard)
		if err != nil {
			t.Fatalf("parseFlags(%q): %v", args, err)
		}
		host, _, err := net.SplitHostPort(cfg.listen)
		if err != nil {
			t.Fatalf("parseFlags(%q) listen %q: %v", args, cfg.listen, err)
		}
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			t.Errorf("parseFlags(%q) listen = %q, want a loopback address", args, cfg.listen)
		}
	}
}

func TestParseFlagsRejectsArguments(t *testing.T) {
	if _, err := parseFlags([]string{"extra"}, io.Discard); err == nil {
		t.Error("parseFlags accepted a positional argument")
	}
}

func TestRunServesUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"--listen", "127.0.0.1:0", "--data-dir", t.TempDir()}, pw)
		pw.Close()
	}()

	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil {
		t.Fatalf("reading startup line: %v (run: %v)", err, <-done)
	}
	go io.Copy(io.Discard, pr)
	url := strings.TrimSpace(strings.TrimPrefix(line, "netmap listening on "))

	resp, err := http.Get(url + "/")
	if err != nil {
		t.Fatalf("GET %s/: %v", url, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET %s/ status = %d, want 200", url, resp.StatusCode)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run after cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after cancel")
	}
}

func testTypes(t *testing.T) *types.Live {
	t.Helper()
	live, err := types.OpenDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return live
}

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	live := testTypes(t)
	st, err := store.Open(t.TempDir(), live, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return newServer(live, st, nil)
}

func TestServesAPI(t *testing.T) {
	srv := newTestServer(t)
	for _, path := range []string{"/api/v1/graph", "/api/v1/importers", "/api/v1/openapi.json"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("GET %s = %d %q, want 200 JSON", path, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/importers", nil))
	if !strings.Contains(rec.Body.String(), `"netplan"`) {
		t.Errorf("GET /api/v1/importers = %s, want the linked-in importers", rec.Body)
	}
}
