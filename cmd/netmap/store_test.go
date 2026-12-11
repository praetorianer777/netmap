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

	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/store"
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

func TestGraphAndPositionsSurviveRestart(t *testing.T) {
	req.Verifies(t, "NETMAP-R102")
	dir := t.TempDir()
	input, err := os.ReadFile("../../internal/importer/netplan/testdata/web01.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const source = "netplan:web01"
	positions := `{"positions":{"web01":{"x":120.5,"y":-40},"absent":{"x":0,"y":7.25}}}`

	url, stop := startRun(t, "--data-dir", dir)
	importStarted := time.Now()
	var imp struct{ ID string }
	if err := json.Unmarshal(call(t, http.MethodPost, url+"/api/v1/imports?source="+source+"&host=web01", string(input), http.StatusCreated), &imp); err != nil {
		t.Fatal(err)
	}
	call(t, http.MethodPost, url+"/api/v1/imports/"+imp.ID+"/confirm", "", http.StatusNoContent)
	importDone := time.Now()
	call(t, http.MethodPut, url+"/api/v1/positions", positions, http.StatusNoContent)
	graphBefore := call(t, http.MethodGet, url+"/api/v1/graph", "", http.StatusOK)
	positionsBefore := call(t, http.MethodGet, url+"/api/v1/positions", "", http.StatusOK)
	stop()

	var g struct {
		Nodes []struct {
			ID    string
			Attrs []struct {
				Name, Source string
				At           time.Time
			}
		}
	}
	if err := json.Unmarshal(graphBefore, &g); err != nil {
		t.Fatal(err)
	}
	values := 0
	for _, n := range g.Nodes {
		for _, a := range n.Attrs {
			values++
			if a.Source != source || a.At.Before(importStarted) || a.At.After(importDone) {
				t.Errorf("value %s of %s from %q at %s, want from %q during the import", a.Name, n.ID, a.Source, a.At, source)
			}
		}
	}
	if values == 0 {
		t.Fatalf("graph before restart holds no values: %s", graphBefore)
	}
	var p struct {
		Positions map[string]struct{ X, Y float64 }
	}
	if err := json.Unmarshal(positionsBefore, &p); err != nil || len(p.Positions) != 2 || p.Positions["web01"].X != 120.5 {
		t.Fatalf("positions before restart = %s (%v), want the two stored", positionsBefore, err)
	}

	url, stop = startRun(t, "--data-dir", dir)
	defer stop()
	if after := call(t, http.MethodGet, url+"/api/v1/graph", "", http.StatusOK); string(after) != string(graphBefore) {
		t.Errorf("graph after restart:\n%s\nwant:\n%s", after, graphBefore)
	}
	if after := call(t, http.MethodGet, url+"/api/v1/positions", "", http.StatusOK); string(after) != string(positionsBefore) {
		t.Errorf("positions after restart:\n%s\nwant:\n%s", after, positionsBefore)
	}
}

func TestDamagedPositionsFileStopsStart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, store.PositionsFileName)
	if err := os.WriteFile(path, []byte(`{"v":1,"positions":`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{"--listen", "127.0.0.1:0", "--data-dir", dir}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("run with a damaged positions file = %v, want an error naming %s", err, path)
	}
}
