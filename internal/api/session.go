package api

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/praetorianer777/netmap/internal/auth"
)

// SessionCookie is the cookie that carries a session token.
const SessionCookie = "netmap_session"

// publicRoutes are the ServeMux patterns that answer without a session
// when sign-in is required.
var publicRoutes = map[string]bool{
	http.MethodPost + " " + Prefix + "/session": true,
}

// maxSignInBytes bounds a sign-in body: a name, a password and JSON.
const maxSignInBytes = 4 << 10

// RequireSignIn makes every route but signing in answer 401 to a request
// without a valid session of a, and refuses state-changing requests that
// a browser sends from another origin. Call it before the Server serves.
func (s *Server) RequireSignIn(a *auth.Auth) {
	s.auth = a
	s.handler = http.NewCrossOriginProtection().Handler(http.HandlerFunc(s.guard))
}

func (s *Server) guard(w http.ResponseWriter, r *http.Request) {
	if _, pattern := s.mux.Handler(r); !publicRoutes[pattern] {
		if _, ok := s.signedIn(r); !ok {
			writeError(w, http.StatusUnauthorized, "sign in first with POST "+Prefix+"/session")
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) signedIn(r *http.Request) (string, bool) {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return "", false
	}
	return s.auth.Session(c.Value)
}

type sessionJSON struct {
	Name           string `json:"name,omitempty"`
	SignInRequired bool   `json:"signInRequired"`
}

type signInJSON struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (s *Server) postSession(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusNotFound, "signing in is off: netmap listens on the local machine only")
		return
	}
	var in signInJSON
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSignInBytes))
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "the body must be a JSON object with name and password")
		return
	}
	client, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		client = r.RemoteAddr
	}
	token, expires, err := s.auth.SignIn(in.Name, []byte(in.Password), client)
	if limit, ok := errors.AsType[*auth.LimitError](err); ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(limit.RetryAfter.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	}
	if errors.Is(err, auth.ErrSignIn) {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, sessionCookie(r, token, expires))
	writeJSON(w, http.StatusOK, sessionJSON{Name: in.Name, SignInRequired: true})
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeJSON(w, http.StatusOK, sessionJSON{})
		return
	}
	name, _ := s.signedIn(r)
	writeJSON(w, http.StatusOK, sessionJSON{Name: name, SignInRequired: true})
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if c, err := r.Cookie(SessionCookie); err == nil {
			s.auth.SignOut(c.Value)
		}
		http.SetCookie(w, sessionCookie(r, "", time.Unix(0, 0)))
	}
	w.WriteHeader(http.StatusNoContent)
}

// sessionCookie is Secure when the request came over TLS, as it always
// does when netmap serves HTTPS; over plain HTTP a Secure cookie would
// never come back.
func sessionCookie(r *http.Request, token string, expires time.Time) *http.Cookie {
	c := &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/api/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	}
	if token == "" {
		c.MaxAge = -1
	}
	return c
}
