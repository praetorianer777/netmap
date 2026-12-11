package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/praetorianer777/netmap/internal/graph"
)

type misfitsJSON struct {
	Misfits []misfitJSON `json:"misfits"`
}

type misfitJSON struct {
	Kind     graph.Subject `json:"kind"`
	ID       graph.ID      `json:"id"`
	Type     string        `json:"type"`
	Layer    graph.Layer   `json:"layer"`
	Problems []problemJSON `json:"problems"`
}

type problemJSON struct {
	Kind      graph.ProblemKind `json:"kind"`
	Attribute string            `json:"attribute,omitempty"`
	TypeLayer graph.Layer       `json:"typeLayer,omitempty"`
}

type typeIn struct {
	Type string `json:"type"`
}

func (s *Server) getMisfits(w http.ResponseWriter, _ *http.Request) {
	out := misfitsJSON{Misfits: []misfitJSON{}}
	s.mu.RLock()
	for _, m := range s.g.Misfits() {
		problems := make([]problemJSON, 0, len(m.Problems))
		for _, p := range m.Problems {
			problems = append(problems, problemJSON{p.Kind, p.Attribute, p.TypeLayer})
		}
		out.Misfits = append(out.Misfits, misfitJSON{m.Subject, m.ID, m.Type, m.Layer, problems})
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) putNodeType(w http.ResponseWriter, r *http.Request) {
	s.putType(w, r, graph.SubjectNode)
}

func (s *Server) putLinkType(w http.ResponseWriter, r *http.Request) {
	s.putType(w, r, graph.SubjectLink)
}

func (s *Server) putType(w http.ResponseWriter, r *http.Request, kind graph.Subject) {
	id := graph.ID(r.PathValue("id"))
	var in typeIn
	if !readBody(w, r, &in) {
		return
	}
	if in.Type == "" {
		writeError(w, http.StatusBadRequest, "the body must name a type")
		return
	}
	s.mu.Lock()
	var err error
	var out any
	n, isNode := s.g.Node(id)
	l, isLink := s.g.Link(id)
	switch {
	case kind == graph.SubjectNode && isNode, kind == graph.SubjectLink && isLink:
		err = s.g.SetType(id, in.Type, s.person(r))
	default:
		err = fmt.Errorf("no %s %q: %w", kind, id, graph.ErrUnknownElement)
	}
	if err == nil {
		if isNode {
			n, _ = s.g.Node(id)
			out = s.node(n)
		} else {
			l, _ = s.g.Link(id)
			out = s.link(l)
		}
	}
	s.mu.Unlock()
	switch {
	case errors.Is(err, graph.ErrUnknownElement):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, graph.ErrUndefinedType), errors.Is(err, graph.ErrLayerMismatch),
		errors.Is(err, graph.ErrUndeclaredAttribute), errors.Is(err, graph.ErrInvalidValue),
		errors.Is(err, graph.ErrMissingRequired):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.saved(w, fmt.Sprintf("give %s %q the type %q", kind, id, in.Type)) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}
