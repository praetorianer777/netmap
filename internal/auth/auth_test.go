package auth

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const pw = "correct horse battery"

func TestAddUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if n, err := CountUsers(dir); err != nil || n != 0 {
		t.Fatalf("CountUsers of a missing folder = %d, %v; want 0", n, err)
	}
	if err := AddUser(dir, "alice", []byte(pw)); err != nil {
		t.Fatal(err)
	}
	if err := AddUser(dir, "bob", []byte(pw)); err != nil {
		t.Fatal(err)
	}
	if n, err := CountUsers(dir); err != nil || n != 2 {
		t.Errorf("CountUsers = %d, %v; want 2", n, err)
	}
	if err := AddUser(dir, "alice", []byte(pw)); !errors.Is(err, ErrUserExists) {
		t.Errorf("adding alice twice: %v, want ErrUserExists", err)
	}
	for _, name := range []string{"", "a b", "ä", strings.Repeat("a", MaxNameLen+1), "x/y"} {
		if err := AddUser(dir, name, []byte(pw)); !errors.Is(err, ErrBadName) {
			t.Errorf("AddUser(%q): %v, want ErrBadName", name, err)
		}
	}
	for _, p := range []string{"short", strings.Repeat("x", MaxPasswordLen+1)} {
		if err := AddUser(dir, "carol", []byte(p)); !errors.Is(err, ErrBadPassword) {
			t.Errorf("AddUser with a %d-byte password: %v, want ErrBadPassword", len(p), err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, UsersFileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), pw) || !strings.Contains(string(b), "$argon2id$") {
		t.Errorf("users file holds the password or no Argon2id hash: %s", b)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dir, UsersFileName))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("users file mode = %v, want 0600", fi.Mode().Perm())
		}
	}
}

func TestSignInAndOut(t *testing.T) {
	dir := t.TempDir()
	if err := AddUser(dir, "alice", []byte(pw)); err != nil {
		t.Fatal(err)
	}
	a := New(dir)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }

	for _, c := range []struct{ name, pw string }{{"alice", "wrong password!"}, {"bob", pw}, {"Alice", pw}} {
		if _, _, err := a.SignIn(c.name, []byte(c.pw), "c1"); !errors.Is(err, ErrSignIn) {
			t.Errorf("SignIn(%q, %q): %v, want ErrSignIn", c.name, c.pw, err)
		}
	}
	token, expires, err := a.SignIn("alice", []byte(pw), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if !expires.Equal(now.Add(SessionTTL)) || len(token) < 40 {
		t.Errorf("token %q expires %v, want a 32-byte token valid for %v", token, expires, SessionTTL)
	}
	if name, ok := a.Session(token); !ok || name != "alice" {
		t.Errorf("Session = %q, %v; want alice", name, ok)
	}
	for _, bad := range []string{"", token + "x", strings.ToUpper(token)} {
		if _, ok := a.Session(bad); ok {
			t.Errorf("Session(%q) is valid", bad)
		}
	}
	other, _, err := a.SignIn("alice", []byte(pw), "c2")
	if err != nil {
		t.Fatal(err)
	}
	a.SignOut(token)
	if _, ok := a.Session(token); ok {
		t.Error("session valid after SignOut")
	}
	if _, ok := a.Session(other); !ok {
		t.Error("SignOut ended another session")
	}
	now = now.Add(SessionTTL)
	if _, ok := a.Session(other); ok {
		t.Error("session valid after it expired")
	}
}

func TestFailedSignInsAreLimited(t *testing.T) {
	dir := t.TempDir()
	if err := AddUser(dir, "alice", []byte(pw)); err != nil {
		t.Fatal(err)
	}
	a := New(dir)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	for range MaxFailures {
		a.SignIn("alice", []byte("wrong password!"), "c1")
	}
	_, _, err := a.SignIn("alice", []byte(pw), "c1")
	limit, ok := errors.AsType[*LimitError](err)
	if !ok || limit.RetryAfter != FailureWindow {
		t.Fatalf("SignIn after %d failures: %v, want a LimitError for %v", MaxFailures, err, FailureWindow)
	}
	if _, _, err := a.SignIn("alice", []byte(pw), "c2"); err != nil {
		t.Errorf("another client is limited too: %v", err)
	}
	now = now.Add(FailureWindow)
	if _, _, err := a.SignIn("alice", []byte(pw), "c1"); err != nil {
		t.Errorf("SignIn after the window passed: %v", err)
	}
}

func TestVerifyPasswordRefusesTamperedHashes(t *testing.T) {
	h, err := hashPassword([]byte(pw))
	if err != nil {
		t.Fatal(err)
	}
	if !verifyPassword(h, []byte(pw)) || verifyPassword(h, []byte(pw+"x")) {
		t.Fatal("verifyPassword does not tell the right password from a wrong one")
	}
	for _, bad := range []string{
		strings.Replace(h, "m=19456", "m=4194304", 1),
		strings.Replace(h, "t=2", "t=1000", 1),
		strings.Replace(h, "argon2id", "argon2i", 1),
		strings.Replace(h, "v=19", "v=16", 1),
		"$argon2id$v=19$m=19456,t=2,p=1$$",
		"",
	} {
		if verifyPassword(bad, []byte(pw)) {
			t.Errorf("verifyPassword accepts %q", bad)
		}
	}
}
