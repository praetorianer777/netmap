package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/praetorianer777/netmap/internal/graph"
)

// codeInUse marks a removal refused because other elements depend on the
// element; the answer names them in dependents.
const codeInUse = "in_use"

type inUseJSON struct {
	errorJSON
	Dependents dependentsJSON `json:"dependents"`
}

type dependentsJSON struct {
	Links     []graph.ID      `json:"links"`
	RidesOver []ridesOverJSON `json:"ridesOver"`
}

type ridesOverJSON struct {
	Upper graph.ID `json:"upper"`
	Lower graph.ID `json:"lower"`
}

func (s *Server) deleteNode(w http.ResponseWriter, r *http.Request) {
	s.removeElement(w, r, graph.SubjectNode)
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request) {
	s.removeElement(w, r, graph.SubjectLink)
}

func (s *Server) removeElement(w http.ResponseWriter, r *http.Request, kind graph.Subject) {
	id := graph.ID(r.PathValue("id"))
	s.mu.Lock()
	var err error
	if kind == graph.SubjectNode {
		err = s.g.RemoveNode(id, s.person(r))
	} else {
		err = s.g.RemoveLink(id, s.person(r))
	}
	s.mu.Unlock()
	if !s.removed(w, err, fmt.Sprintf("remove %s %q", kind, id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteNodeRidesOver(w http.ResponseWriter, r *http.Request) {
	s.changeElement(w, r, graph.SubjectNode, func(id graph.ID) (string, error) {
		lower := graph.ID(r.PathValue("lower"))
		return fmt.Sprintf("remove that %q rides over %q", id, lower), s.g.RemoveRidesOver(id, lower, s.person(r))
	})
}

func (s *Server) deleteLinkRidesOver(w http.ResponseWriter, r *http.Request) {
	s.changeElement(w, r, graph.SubjectLink, func(id graph.ID) (string, error) {
		lower := graph.ID(r.PathValue("lower"))
		return fmt.Sprintf("remove that %q rides over %q", id, lower), s.g.RemoveRidesOver(id, lower, s.person(r))
	})
}

func (s *Server) deleteNodeAttr(w http.ResponseWriter, r *http.Request) {
	s.changeElement(w, r, graph.SubjectNode, func(id graph.ID) (string, error) { return s.removeAttr(r, id) })
}

func (s *Server) deleteLinkAttr(w http.ResponseWriter, r *http.Request) {
	s.changeElement(w, r, graph.SubjectLink, func(id graph.ID) (string, error) { return s.removeAttr(r, id) })
}

// removeAttr must be called with mu held for writing.
func (s *Server) removeAttr(r *http.Request, id graph.ID) (string, error) {
	name, state := r.PathValue("name"), graph.State(r.PathValue("state"))
	what := fmt.Sprintf("remove the %s value of %q of %q", state, name, id)
	if state != graph.Intended && state != graph.Observed {
		return what, fmt.Errorf("%s: %w: state must be intended or observed", what, graph.ErrUnknownValue)
	}
	return what, s.g.RemoveAttr(id, name, state, s.person(r))
}

// changeElement runs change on the node or link the request names, with mu
// held for writing, and answers with the element as it is afterwards.
func (s *Server) changeElement(w http.ResponseWriter, r *http.Request, kind graph.Subject, change func(graph.ID) (string, error)) {
	id := graph.ID(r.PathValue("id"))
	s.mu.Lock()
	var what string
	var err error
	var out any
	_, isNode := s.g.Node(id)
	_, isLink := s.g.Link(id)
	if kind == graph.SubjectNode && isNode || kind == graph.SubjectLink && isLink {
		what, err = change(id)
	} else {
		what, err = fmt.Sprintf("change %s %q", kind, id), fmt.Errorf("no %s %q: %w", kind, id, graph.ErrUnknownElement)
	}
	if err == nil {
		if n, ok := s.g.Node(id); ok {
			out = s.node(n)
		} else if l, ok := s.g.Link(id); ok {
			out = s.link(l)
		}
	}
	s.mu.Unlock()
	if !s.removed(w, err, what) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// removed answers a failed removal or a failed save and reports whether
// the removal went through and was saved.
func (s *Server) removed(w http.ResponseWriter, err error, what string) bool {
	if inUse, ok := errors.AsType[*graph.InUseError](err); ok {
		out := inUseJSON{errorJSON{Error: err.Error(), Code: codeInUse}, dependentsJSON{Links: []graph.ID{}, RidesOver: []ridesOverJSON{}}}
		out.Dependents.Links = append(out.Dependents.Links, inUse.Links...)
		for _, rel := range inUse.RidesOver {
			out.Dependents.RidesOver = append(out.Dependents.RidesOver, ridesOverJSON{rel[0], rel[1]})
		}
		writeJSON(w, http.StatusConflict, out)
		return false
	}
	switch {
	case errors.Is(err, graph.ErrUnknownNode), errors.Is(err, graph.ErrUnknownElement),
		errors.Is(err, graph.ErrUnknownRidesOver), errors.Is(err, graph.ErrUnknownValue):
		writeError(w, http.StatusNotFound, err.Error())
		return false
	case errors.Is(err, graph.ErrMissingRequired):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return false
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return false
	}
	return s.saved(w, what)
}
