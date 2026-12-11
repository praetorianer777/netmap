package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
)

// requireWebBuildEnv makes TestBuiltProgramServesMap fail instead of
// accepting the placeholder page when web/dist/app was not built. CI and
// the release workflow set it after `npm run build`.
const requireWebBuildEnv = "NETMAP_REQUIRE_WEB_BUILD"

func TestBuiltProgramServesMap(t *testing.T) {
	req.Verifies(t, "NETMAP-R110")
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go toolchain is not on PATH, so the program cannot be built")
	}

	wantIndex, built := expectedIndex(t)

	const wantVersion = "v0.0.0-release-test"
	bin := filepath.Join(t.TempDir(), "netmap")
	build := exec.Command(goTool, "build", "-trimpath",
		"-ldflags", "-X main.version="+wantVersion, "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	emptyDir := t.TempDir()
	versionCmd := exec.Command(bin, "--version")
	versionCmd.Dir = emptyDir
	out, err := versionCmd.Output()
	if err != nil {
		t.Fatalf("netmap --version: %v", err)
	}
	if got := strings.TrimSpace(string(out)); !strings.HasPrefix(got, "netmap "+wantVersion) {
		t.Errorf("netmap --version = %q, want it to start with %q", got, "netmap "+wantVersion)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	srv := exec.CommandContext(ctx, bin, "--listen", "127.0.0.1:0", "--data-dir", t.TempDir())
	srv.Dir = emptyDir
	srv.Cancel = func() error { return srv.Process.Signal(os.Interrupt) }
	srv.WaitDelay = 5 * time.Second
	stderr, err := srv.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("starting netmap: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		srv.Wait()
	})
	line, err := bufio.NewReader(stderr).ReadString('\n')
	if err != nil {
		t.Fatalf("reading startup line: %v", err)
	}
	go io.Copy(io.Discard, stderr)
	url := strings.TrimSpace(strings.TrimPrefix(line, "netmap listening on "))

	page := call(t, http.MethodGet, url+"/", "", http.StatusOK)
	if !bytes.Equal(page, wantIndex) {
		t.Errorf("GET / served a different page than the web build:\n%s", page)
	}
	if !built {
		t.Logf("web/dist/app is not built, so the placeholder was checked; set %s=1 to require the web build", requireWebBuildEnv)
	}
	call(t, http.MethodGet, url+"/api/v1/graph", "", http.StatusOK)

	entries, err := os.ReadDir(emptyDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("netmap created %s in its working directory", e.Name())
	}
}

// expectedIndex returns the index.html a program built from this checkout
// must serve: that of the web build when there is one, else the placeholder.
func expectedIndex(t *testing.T) ([]byte, bool) {
	t.Helper()
	app, err := os.ReadFile(filepath.Join("..", "..", "web", "dist", "app", "index.html"))
	if err == nil {
		return app, true
	}
	if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if os.Getenv(requireWebBuildEnv) != "" {
		t.Fatalf("%s is set but web/dist/app/index.html is missing; run npm run build in web first", requireWebBuildEnv)
	}
	placeholder, err := os.ReadFile(filepath.Join("..", "..", "web", "dist", "placeholder", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return placeholder, false
}
