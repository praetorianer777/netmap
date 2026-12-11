package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
)

func TestTypesDirPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		env     string
		wantDir string
		wantSet bool
	}{
		{"default", nil, "", defaultTypesDir, false},
		{"environment", nil, "/etc/netmap/types", "/etc/netmap/types", true},
		{"flag", []string{"--types-dir", "/srv/types"}, "", "/srv/types", true},
		{"flag over environment", []string{"--types-dir", "/srv/types"}, "/etc/netmap/types", "/srv/types", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(typesDirEnv, tc.env)
			cfg, err := parseFlags(tc.args, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.typesDir != tc.wantDir || cfg.typesDirSet != tc.wantSet {
				t.Errorf("types dir = %q (set %v), want %q (set %v)", cfg.typesDir, cfg.typesDirSet, tc.wantDir, tc.wantSet)
			}
		})
	}
}

func TestMissingDefaultTypesDirUsesBuiltins(t *testing.T) {
	live, err := openTypes(config{typesDir: filepath.Join(t.TempDir(), "types")})
	if err != nil {
		t.Fatalf("missing default folder: %v", err)
	}
	if !live.HasNodeType("router") {
		t.Error("built-in type router missing")
	}
}

func TestMissingConfiguredTypesDirFails(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "types")
	t.Setenv(typesDirEnv, missing)
	err := run(context.Background(), []string{"--listen", "127.0.0.1:0"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("run with a missing configured folder = %v, want an error naming %s", err, missing)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestTypeReloadsLogged(t *testing.T) {
	dir := t.TempDir()
	live, err := openTypes(config{typesDir: dir, typesDirSet: true})
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu sync.Mutex
		g  = graph.New(live)
	)
	undefined := func() ([]graph.Node, []graph.Link) {
		mu.Lock()
		defer mu.Unlock()
		return g.UndefinedTypes()
	}
	var out syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchTypes(ctx, live, dir, 10*time.Millisecond, undefined, &out)
	}()
	defer func() { cancel(); <-done }()

	waitFor := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if strings.Contains(out.String(), want) {
				return
			}
		}
		t.Fatalf("output %q does not contain %q", out.String(), want)
	}
	write := func(data string) {
		t.Helper()
		tmp := filepath.Join(dir, ".x.yaml.tmp")
		if err := os.WriteFile(tmp, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, filepath.Join(dir, "x.yaml")); err != nil {
			t.Fatal(err)
		}
	}

	write("types:\n  - {name: sdwan-edge, kind: node, layer: overlay, attributes: [{name: id}], identity: [id]}\n")
	waitFor("types reloaded from " + dir + ": added sdwan-edge")
	mu.Lock()
	err = g.AddNode(graph.Node{ID: "e1", Type: "sdwan-edge", Layer: graph.Overlay}, graph.AttrValue{Name: "id", State: graph.Intended, Value: "E1", Source: "user:alice"})
	mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	write("types:\n  - {name: router, kind: node, layer: l3, attributes: [{name: id}], identity: [id]}\n")
	waitFor(`not reloaded, previous types stay in use: x.yaml: type "router"`)
	write("types:\n  - {name: sdwan-router, kind: node, layer: overlay, attributes: [{name: id}], identity: [id]}\n")
	waitFor(`types reloaded from ` + dir + `: added sdwan-router; removed sdwan-edge
netmap: node "e1" has type "sdwan-edge", which is no longer defined
`)
}
