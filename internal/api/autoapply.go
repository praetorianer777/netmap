package api

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/merge"
)

// autoApply holds the sources whose imports apply without confirmation.
// It is held in memory only.
type autoApply struct {
	mu      sync.RWMutex
	sources map[string]bool
}

func (a *autoApply) has(source string) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.sources[source]
}

func (a *autoApply) list() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := slices.Sorted(maps.Keys(a.sources))
	if out == nil {
		out = []string{}
	}
	return out
}

func (a *autoApply) set(sources []string) {
	m := make(map[string]bool, len(sources))
	for _, s := range sources {
		m[s] = true
	}
	a.mu.Lock()
	a.sources = m
	a.mu.Unlock()
}

type autoApplyJSON struct {
	Sources []string `json:"sources"`
}

func (s *Server) getAutoApply(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, autoApplyJSON{s.autoApply.list()})
}

func (s *Server) putAutoApply(w http.ResponseWriter, r *http.Request) {
	var in autoApplyJSON
	if !readBody(w, r, &in) {
		return
	}
	if in.Sources == nil {
		writeError(w, http.StatusBadRequest, "the body must carry the array sources")
		return
	}
	for i, src := range in.Sources {
		if strings.TrimSpace(src) == "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("source %d is empty", i))
			return
		}
	}
	s.autoApply.set(in.Sources)
	w.WriteHeader(http.StatusNoContent)
}

// stageOrApply stages frag as a pending import, or applies it right away
// when source is marked for automatic application. It reports whether it
// applied the import. Staging and applying happen under one write lock, so
// no other change slips in between and outdates the preview.
func (s *Server) stageOrApply(frag importer.Fragment, source string) (merge.Staged, bool, error) {
	if !s.autoApply.has(source) {
		// Staging only reads the graph, so readers may run alongside it;
		// Pending serialises its own calls.
		s.mu.RLock()
		defer s.mu.RUnlock()
		staged, err := s.pending.Stage(frag, source)
		return staged, false, err
	}
	s.mu.Lock()
	staged, err := s.pending.Stage(frag, source)
	if err == nil {
		err = s.pending.Confirm(staged.ID)
		if err != nil {
			err = errApply{err}
		}
	}
	s.mu.Unlock()
	if err != nil {
		return merge.Staged{}, false, err
	}
	if s.save != nil {
		if serr := s.save(); serr != nil {
			return staged, true, errApply{fmt.Errorf("import from %q: applied but not saved: %w", source, serr)}
		}
	}
	return staged, true, nil
}

// errApply reports that applying an import failed after it was staged.
type errApply struct{ err error }

func (e errApply) Error() string { return e.err.Error() }
func (e errApply) Unwrap() error { return e.err }

func isApplyError(err error) bool {
	_, ok := errors.AsType[errApply](err)
	return ok
}
