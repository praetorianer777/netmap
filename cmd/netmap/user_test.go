package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/auth"
	"github.com/praetorianer777/netmap/internal/store"
)

func TestUserAdd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := runUser([]string{"add", "alice", "--data-dir", dir}, strings.NewReader("correct horse battery\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := runUser([]string{"add", "--data-dir", dir, "bob"}, strings.NewReader("correct horse battery"), io.Discard); err != nil {
		t.Fatal(err)
	}
	if n, err := auth.CountUsers(dir); err != nil || n != 2 {
		t.Errorf("users after two adds = %d, %v; want 2", n, err)
	}
	a := auth.New(dir)
	if _, _, err := a.SignIn("alice", []byte("correct horse battery"), "test"); err != nil {
		t.Errorf("alice cannot sign in with the password read from stdin: %v", err)
	}
	for _, args := range [][]string{nil, {"remove", "alice"}, {"add"}, {"add", "carol", "dave"}} {
		if err := runUser(args, strings.NewReader("correct horse battery\n"), io.Discard); err == nil {
			t.Errorf("runUser(%q) succeeded", args)
		}
	}
	if err := runUser([]string{"add", "carol", "--data-dir", dir}, strings.NewReader("short\n"), io.Discard); err == nil {
		t.Error("runUser accepted a short password")
	}
}

func TestSignInFor(t *testing.T) {
	dir := t.TempDir()
	for _, ip := range []string{"127.0.0.1", "::1"} {
		if a, err := signInFor(&net.TCPAddr{IP: net.ParseIP(ip), Port: 8080}, dir); a != nil || err != nil {
			t.Errorf("signInFor(%s) = %v, %v; want no sign-in on loopback", ip, a, err)
		}
	}
	for _, ip := range []string{"0.0.0.0", "::", "192.0.2.1"} {
		_, err := signInFor(&net.TCPAddr{IP: net.ParseIP(ip), Port: 8080}, dir)
		if err == nil || !strings.Contains(err.Error(), "netmap user add") {
			t.Errorf("signInFor(%s) without users: %v, want an error that says how to add a user", ip, err)
		}
	}
	if err := auth.AddUser(dir, "alice", []byte("correct horse battery")); err != nil {
		t.Fatal(err)
	}
	if a, err := signInFor(&net.TCPAddr{IP: net.ParseIP("0.0.0.0"), Port: 8080}, dir); a == nil || err != nil {
		t.Errorf("signInFor(0.0.0.0) with a user = %v, %v; want sign-in", a, err)
	}
}

func TestRunRefusesNetworkWithoutUsers(t *testing.T) {
	err := run(context.Background(), []string{"--listen", "0.0.0.0:0", "--data-dir", t.TempDir()}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "netmap user add") {
		t.Errorf("run on 0.0.0.0 without users: %v, want an error that says how to add a user", err)
	}
}

func TestServerWithSignInServesOnlyTheShell(t *testing.T) {
	dir := t.TempDir()
	if err := auth.AddUser(dir, "alice", []byte("correct horse battery")); err != nil {
		t.Fatal(err)
	}
	live := testTypes(t)
	st, err := store.Open(t.TempDir(), live, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := newServer(live, st, auth.New(dir))
	for path, want := range map[string]int{
		"/":                    http.StatusOK,
		"/healthz":             http.StatusOK,
		"/api/v1/graph":        http.StatusUnauthorized,
		"/api/v1/positions":    http.StatusUnauthorized,
		"/api/v1/openapi.json": http.StatusUnauthorized,
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s = %d, want %d", path, rec.Code, want)
		}
	}
}
