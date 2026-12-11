package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// SessionTTL is how long a session lasts after signing in.
const SessionTTL = 12 * time.Hour

// MaxFailures failed sign-ins from one client within FailureWindow make
// further sign-ins from that client fail until the window has passed.
const (
	MaxFailures   = 5
	FailureWindow = 15 * time.Minute
)

// maxHashing bounds the Argon2id computations that run at once: each holds
// 19 MiB, so unbounded parallel sign-ins could exhaust memory.
const maxHashing = 4

// ErrSignIn reports a wrong name or password. It does not say which.
var ErrSignIn = errors.New("wrong name or password")

// LimitError reports a client that failed to sign in too often.
type LimitError struct {
	RetryAfter time.Duration
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("too many failed sign-ins; try again in %s", e.RetryAfter.Round(time.Second))
}

// Auth signs users of a data folder in and keeps their sessions in
// memory, so that a restart signs everybody out. It reads the users file
// on every sign-in, so a user added while netmap runs can sign in at once.
// A session ends as soon as the users file no longer holds its user with
// the password it signed in with, so that removing a user or changing a
// password with another process takes effect at once. It is safe for
// concurrent use.
type Auth struct {
	dir string
	// Now is the clock; tests replace it before the first call.
	Now func() time.Time

	hashing chan struct{}

	mu       sync.Mutex
	sessions map[[sha256.Size]byte]session
	failures map[string]failure

	dummyOnce sync.Once
	dummy     string

	cacheMu    sync.Mutex
	cacheInfo  os.FileInfo
	cacheUsers []user
}

type session struct {
	name    string
	hash    string
	expires time.Time
}

type failure struct {
	count int
	first time.Time
}

// New returns an Auth for the users file in dir.
func New(dir string) *Auth {
	return &Auth{
		dir:      dir,
		Now:      time.Now,
		hashing:  make(chan struct{}, maxHashing),
		sessions: map[[sha256.Size]byte]session{},
		failures: map[string]failure{},
	}
}

// SignIn checks name and password and returns a new session token and
// when it expires. client names who signs in, such as the remote IP
// address, for the limit on failed sign-ins. It returns ErrSignIn for a
// wrong name or password and a *LimitError when client failed too often.
func (a *Auth) SignIn(name string, password []byte, client string) (string, time.Time, error) {
	if err := a.checkLimit(client); err != nil {
		return "", time.Time{}, err
	}
	users, err := readUsers(a.dir)
	if err != nil {
		return "", time.Time{}, err
	}
	hash, found := "", false
	for _, u := range users {
		if u.Name == name {
			hash, found = u.Hash, true
		}
	}
	// An unknown name is checked against a dummy hash, so that the answer
	// takes as long as for a known one and does not tell which names exist.
	if !found {
		hash = a.dummyHash()
	}
	a.hashing <- struct{}{}
	ok := len(password) <= MaxPasswordLen && verifyPassword(hash, password) && found
	<-a.hashing
	if !ok {
		a.fail(client)
		return "", time.Time{}, ErrSignIn
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := a.Now()
	expires := now.Add(SessionTTL)
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.failures, client)
	for k, s := range a.sessions {
		if !now.Before(s.expires) {
			delete(a.sessions, k)
		}
	}
	a.sessions[sha256.Sum256([]byte(token))] = session{name, hash, expires}
	return token, expires, nil
}

// Session returns the name of the user token belongs to, and false when
// token is no session or has expired.
func (a *Auth) Session(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	// Sessions are keyed by the token's hash, so that looking one up does
	// not compare the token itself byte by byte.
	key := sha256.Sum256([]byte(token))
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[key]
	if !ok {
		return "", false
	}
	if !a.Now().Before(s.expires) {
		delete(a.sessions, key)
		return "", false
	}
	a.mu.Unlock()
	current, err := a.currentHash(s.name)
	a.mu.Lock()
	if err != nil || current != s.hash {
		delete(a.sessions, key)
		return "", false
	}
	return s.name, true
}

// currentHash returns the password hash the users file holds for name,
// or "" when it holds no such user. The file is read again only when it
// was replaced or changed since the last read, so that checking a session
// costs a stat rather than a read.
func (a *Auth) currentHash(name string) (string, error) {
	fi, err := os.Stat(filepath.Join(a.dir, UsersFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	c := a.cacheInfo
	if c == nil || !os.SameFile(c, fi) || !c.ModTime().Equal(fi.ModTime()) || c.Size() != fi.Size() {
		// Stat before read: a file replaced in between is read in its new
		// form under the old info, and so read again on the next check.
		users, err := readUsers(a.dir)
		if err != nil {
			return "", err
		}
		a.cacheInfo, a.cacheUsers = fi, users
	}
	for _, u := range a.cacheUsers {
		if u.Name == name {
			return u.Hash, nil
		}
	}
	return "", nil
}

// SignOut ends the session of token, if there is one.
func (a *Auth) SignOut(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, sha256.Sum256([]byte(token)))
}

func (a *Auth) checkLimit(client string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.failures[client]
	if !ok || f.count < MaxFailures {
		return nil
	}
	left := f.first.Add(FailureWindow).Sub(a.Now())
	if left <= 0 {
		delete(a.failures, client)
		return nil
	}
	return &LimitError{RetryAfter: left}
}

func (a *Auth) fail(client string) {
	now := a.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.failures) > 1024 {
		for k, f := range a.failures {
			if now.Sub(f.first) >= FailureWindow {
				delete(a.failures, k)
			}
		}
	}
	f := a.failures[client]
	if f.count == 0 || now.Sub(f.first) >= FailureWindow {
		f = failure{first: now}
	}
	f.count++
	a.failures[client] = f
}

func (a *Auth) dummyHash() string {
	a.dummyOnce.Do(func() {
		pw := make([]byte, 32)
		rand.Read(pw)
		a.dummy, _ = hashPassword(pw)
	})
	return a.dummy
}
