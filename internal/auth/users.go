// Package auth signs people in to netmap: the user accounts kept in the
// data folder, the sessions of those who signed in, and a limit on failed
// sign-ins.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// UsersFileName is the name of the file in the data folder that holds the
// user accounts.
//
// The file is one JSON object, readable by its owner only:
//
//	{"v": 1, "users": [{"name": "alice", "hash": "$argon2id$v=19$m=19456,t=2,p=1$<salt>$<key>"}]}
//
// hash is the password's Argon2id key in the PHC string format. The file
// is replaced as a whole when a user is added, removed or given a new
// password, so that it holds the old or the new accounts after a crash,
// never a mix.
const UsersFileName = "users.json"

// UsersVersion is the users file format version this package writes.
const UsersVersion = 1

// MinPasswordLen and MaxPasswordLen bound a password's length in bytes.
const (
	MinPasswordLen = 12
	MaxPasswordLen = 1024
)

// MaxNameLen is the longest user name in bytes.
const MaxNameLen = 64

var (
	// ErrUserExists reports a user name that is taken.
	ErrUserExists = errors.New("user exists")
	// ErrNoUser reports a user name the users file does not hold.
	ErrNoUser = errors.New("no such user")
	// ErrBadName reports a user name that is empty, too long or holds
	// characters other than letters, digits and . _ - @.
	ErrBadName = errors.New("a user name is 1 to 64 letters, digits and . _ - @")
	// ErrBadPassword reports a password that is too short or too long.
	ErrBadPassword = fmt.Errorf("a password is %d to %d bytes long", MinPasswordLen, MaxPasswordLen)
)

// OWASP's Argon2id minimum: 19 MiB, two passes, one lane.
const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16
)

type usersFile struct {
	V     int    `json:"v"`
	Users []user `json:"users"`
}

type user struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
}

func checkName(name string) error {
	if name == "" || len(name) > MaxNameLen {
		return ErrBadName
	}
	for _, c := range name {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.ContainsRune("._-@", c):
		default:
			return ErrBadName
		}
	}
	return nil
}

// AddUser adds a user with password to the users file in dir, creating
// the folder and the file when they are missing. Running it while another
// AddUser writes the same file may lose one of the two users.
func AddUser(dir, name string, password []byte) error {
	if err := checkName(name); err != nil {
		return err
	}
	if len(password) < MinPasswordLen || len(password) > MaxPasswordLen {
		return ErrBadPassword
	}
	users, err := readUsers(dir)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.Name == name {
			return fmt.Errorf("%w: %s", ErrUserExists, name)
		}
	}
	h, err := hashPassword(password)
	if err != nil {
		return err
	}
	return writeUsers(dir, append(users, user{name, h}))
}

// RemoveUser removes the user name from the users file in dir. Sessions
// of that user end at their next request.
func RemoveUser(dir, name string) error {
	users, err := readUsers(dir)
	if err != nil {
		return err
	}
	for i, u := range users {
		if u.Name == name {
			return writeUsers(dir, append(users[:i:i], users[i+1:]...))
		}
	}
	return fmt.Errorf("%w: %s", ErrNoUser, name)
}

// SetPassword replaces the password of the user name in the users file in
// dir. Sessions of that user end at their next request.
func SetPassword(dir, name string, password []byte) error {
	if len(password) < MinPasswordLen || len(password) > MaxPasswordLen {
		return ErrBadPassword
	}
	users, err := readUsers(dir)
	if err != nil {
		return err
	}
	for i, u := range users {
		if u.Name == name {
			h, err := hashPassword(password)
			if err != nil {
				return err
			}
			users[i].Hash = h
			return writeUsers(dir, users)
		}
	}
	return fmt.Errorf("%w: %s", ErrNoUser, name)
}

// ListUsers returns the names in the users file in dir, in the order they
// were added.
func ListUsers(dir string) ([]string, error) {
	users, err := readUsers(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.Name
	}
	return names, nil
}

// CountUsers returns how many users the users file in dir holds; a
// missing file holds none.
func CountUsers(dir string) (int, error) {
	users, err := readUsers(dir)
	return len(users), err
}

func readUsers(dir string) ([]user, error) {
	path := filepath.Join(dir, UsersFileName)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f usersFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("users %s: %w", path, err)
	}
	if f.V != UsersVersion {
		return nil, fmt.Errorf("users %s: format version %d, want %d", path, f.V, UsersVersion)
	}
	return f.Users, nil
}

func writeUsers(dir string, users []user) (err error) {
	path := filepath.Join(dir, UsersFileName)
	defer func() {
		if err != nil {
			err = fmt.Errorf("users %s: %w", path, err)
		}
	}()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(usersFile{V: UsersVersion, Users: users}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, UsersFileName+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		return err
	}
	if _, err = tmp.Write(append(data, '\n')); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

var b64 = base64.RawStdEncoding

func hashPassword(password []byte) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey(password, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// verifyPassword reports whether password matches encoded. Parameters
// beyond these bounds are refused, so that an edited users file cannot
// make a sign-in take all memory or time.
func verifyPassword(encoded string, password []byte) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return false
	}
	var m, t, p uint64
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, _ := strings.Cut(kv, "=")
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return false
		}
		switch k {
		case "m":
			m = n
		case "t":
			t = n
		case "p":
			p = n
		default:
			return false
		}
	}
	if m < 8 || m > 1<<20 || t < 1 || t > 16 || p < 1 || p > 16 {
		return false
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return false
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return false
	}
	got := argon2.IDKey(password, salt, uint32(t), uint32(m), uint8(p), uint32(len(key)))
	return subtle.ConstantTimeCompare(got, key) == 1
}
