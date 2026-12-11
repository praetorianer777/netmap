package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/praetorianer777/netmap/internal/graph"
)

type locationIn struct {
	Name   string      `json:"name"`
	Level  graph.Level `json:"level"`
	Parent graph.ID    `json:"parent"`
}

type placementIn struct {
	Location graph.ID `json:"location"`
}

func (s *Server) postLocation(w http.ResponseWriter, r *http.Request) {
	var in locationIn
	if !readBody(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "a location needs a name")
		return
	}
	s.mu.Lock()
	loc := graph.Location{ID: s.newLocationID(name), Name: name, Level: in.Level, Parent: in.Parent, Source: s.person(r)}
	err := s.g.AddLocation(loc)
	s.mu.Unlock()
	switch {
	case errors.Is(err, graph.ErrInvalidLevel):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, graph.ErrUnknownLocation):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, graph.ErrInvalidParent):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.saved(w, fmt.Sprintf("create location %q", loc.ID)) {
		return
	}
	writeJSON(w, http.StatusCreated, locationOf(loc))
}

func (s *Server) putNodeLocation(w http.ResponseWriter, r *http.Request) {
	id := graph.ID(r.PathValue("id"))
	var in placementIn
	if !readBody(w, r, &in) {
		return
	}
	if in.Location == "" {
		writeError(w, http.StatusBadRequest, "the body must name a location")
		return
	}
	s.mu.Lock()
	err := s.g.Place(id, in.Location, s.person(r))
	var out nodeJSON
	if err == nil {
		n, _ := s.g.Node(id)
		out = s.node(n)
	}
	s.mu.Unlock()
	switch {
	case errors.Is(err, graph.ErrUnknownNode), errors.Is(err, graph.ErrUnknownLocation):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.saved(w, fmt.Sprintf("place %q in %q", id, in.Location)) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// person returns the source of a change a person makes through r:
// "user:" and the name of the signed-in user, or LocalUser when signing in
// is off.
func (s *Server) person(r *http.Request) string {
	if s.auth != nil {
		if name, ok := s.signedIn(r); ok {
			return "user:" + name
		}
	}
	return LocalUser
}

// LocalUser is the source of changes a person makes while signing in is
// off, which happens only when netmap listens on the local machine.
const LocalUser = "user:local"

// saved calls save after a change to the graph. When save fails it answers
// 500 and returns false: the change is then applied but not saved.
func (s *Server) saved(w http.ResponseWriter, what string) bool {
	if s.save == nil {
		return true
	}
	if err := s.save(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("%s: applied but not saved: %v", what, err))
		return false
	}
	return true
}

// newLocationID derives a location ID from name: its letters and digits in
// lower case, joined by hyphens, with a number appended when another
// location holds the ID already. The ID is fixed once the location exists,
// so it stays the same for all who refer to it. It must be called with mu
// held for writing.
func (s *Server) newLocationID(name string) graph.ID {
	base := slug(name)
	id := graph.ID(base)
	for i := 2; ; i++ {
		if _, taken := s.g.Location(id); !taken {
			return id
		}
		id = graph.ID(base + "-" + strconv.Itoa(i))
	}
}

const maxSlug = 48

func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			if b.Len() >= maxSlug {
				break
			}
			continue
		}
		dash = true
	}
	if b.Len() == 0 {
		return "location"
	}
	return b.String()
}

// readBody decodes the JSON object in r's body into v. It writes the error
// response itself and returns false when the body is too large or not a
// single object v accepts.
func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := decodeOne(http.MaxBytesReader(w, r.Body, MaxBodyBytes), v)
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body larger than %d bytes", MaxBodyBytes))
		return false
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func decodeOne(body io.Reader, v any) error {
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if dec.More() {
		return errors.New("read body: more than one JSON value in the body")
	}
	return nil
}
