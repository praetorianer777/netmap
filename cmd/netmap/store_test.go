package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startRun runs netmap with args and returns its base URL and a function
// that stops it and waits for run to return.
func startRun(t *testing.T, args ...string) (string, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, append([]string{"--listen", "127.0.0.1:0"}, args...), pw)
		pw.Close()
	}()
	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil {
		cancel()
		t.Fatalf("reading startup line: %v (run: %v)", err, <-done)
	}
	go io.Copy(io.Discard, pr)
	stop := func() {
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
	return strings.TrimSpace(strings.TrimPrefix(line, "netmap listening on ")), stop
}

func call(t *testing.T, method, url, body string, want int) []byte {
	t.Helper()
	r, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s = %d %s, want %d", method, url, resp.StatusCode, out, want)
	}
	return out
}

func TestGraphSurvivesServerRestart(t *testing.T) {
	dir := t.TempDir()
	input, err := os.ReadFile("../../internal/importer/netplan/testdata/web01.yaml")
	if err != nil {
		t.Fatal(err)
	}

	url, stop := startRun(t, "--data-dir", dir)
	var imp struct{ ID string }
	if err := json.Unmarshal(call(t, http.MethodPost, url+"/api/v1/imports?source=netplan:web01&host=web01", string(input), http.StatusCreated), &imp); err != nil {
		t.Fatal(err)
	}
	call(t, http.MethodPost, url+"/api/v1/imports/"+imp.ID+"/confirm", "", http.StatusNoContent)
	before := call(t, http.MethodGet, url+"/api/v1/graph", "", http.StatusOK)
	changes := call(t, http.MethodGet, url+"/api/v1/changes?from=2000-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", "", http.StatusOK)
	stop()

	if !strings.Contains(string(before), "web01") {
		t.Fatalf("graph before restart lacks the imported host: %s", before)
	}
	url, stop = startRun(t, "--data-dir", dir)
	defer stop()
	if after := call(t, http.MethodGet, url+"/api/v1/graph", "", http.StatusOK); string(after) != string(before) {
		t.Errorf("graph after restart:\n%s\nwant:\n%s", after, before)
	}
	if after := call(t, http.MethodGet, url+"/api/v1/changes?from=2000-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", "", http.StatusOK); string(after) != string(changes) {
		t.Errorf("changes after restart:\n%s\nwant:\n%s", after, changes)
	}
}

func TestDataDirFromEnvironment(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "netmap")
	t.Setenv(dataDirEnv, dir)
	cfg, err := parseFlags(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.dataDir != dir {
		t.Errorf("data folder = %q, want %q from $%s", cfg.dataDir, dir, dataDirEnv)
	}
	cfg, err = parseFlags([]string{"--data-dir", "elsewhere"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.dataDir != "elsewhere" {
		t.Errorf("data folder = %q, want the flag to win over $%s", cfg.dataDir, dataDirEnv)
	}
	t.Setenv(dataDirEnv, "")
	if cfg, _ := parseFlags(nil, io.Discard); cfg.dataDir != defaultDataDir {
		t.Errorf("default data folder = %q, want %q", cfg.dataDir, defaultDataDir)
	}
}
