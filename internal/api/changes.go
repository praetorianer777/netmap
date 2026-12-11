package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
)

type changesJSON struct {
	Changes []changeJSON `json:"changes"`
}

type changeJSON struct {
	Kind    graph.ChangeKind `json:"kind"`
	Subject graph.Subject    `json:"subject"`
	At      time.Time        `json:"at"`
	Source  string           `json:"source"`
	ID      graph.ID         `json:"id"`
	Lower   graph.ID         `json:"lower,omitempty"`
	Name    string           `json:"name,omitempty"`
	State   graph.State      `json:"state,omitempty"`
	Old     string           `json:"old,omitempty"`
	New     string           `json:"new,omitempty"`
}

func (s *Server) getChanges(w http.ResponseWriter, r *http.Request) {
	var bounds [2]time.Time
	for i, name := range []string{"from", "to"} {
		v := r.URL.Query().Get(name)
		if v == "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("parameter %s is missing; give an RFC 3339 time", name))
			return
		}
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("parameter %s: %q is not an RFC 3339 time", name, v))
			return
		}
		bounds[i] = t
	}
	if bounds[0].After(bounds[1]) {
		writeError(w, http.StatusBadRequest, "parameter from is after parameter to")
		return
	}
	out := changesJSON{Changes: []changeJSON{}}
	s.mu.RLock()
	for _, c := range s.g.Changes(bounds[0], bounds[1]) {
		out.Changes = append(out.Changes, changeJSON{c.Kind, c.Subject, c.At, c.Source, c.ID, c.Lower, c.Name, c.State, c.Old, c.New})
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}
