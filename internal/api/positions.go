package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"sync"

	"github.com/praetorianer777/netmap/internal/graph"
)

// Position is where a node sits on the map, in the map's own coordinates.
// It is view data: the graph does not know about it.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// positions holds the map's node positions by node ID. IDs need not name a
// node of the graph: a node that an import removes may come back with a
// later import and should come back where the user put it.
type positions struct {
	mu sync.RWMutex
	m  map[graph.ID]Position
	// save makes a full set of positions durable; nil when positions are
	// held in memory only.
	save func(map[graph.ID]Position) error
}

func (p *positions) all() map[graph.ID]Position {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[graph.ID]Position, len(p.m))
	maps.Copy(out, p.m)
	return out
}

// put stores in on top of the held positions. When save fails, the held
// positions stay as they were, so they match what was last saved.
func (p *positions) put(in map[graph.ID]Position) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := maps.Clone(p.m)
	if next == nil {
		next = make(map[graph.ID]Position, len(in))
	}
	maps.Copy(next, in)
	if p.save != nil {
		if err := p.save(maps.Clone(next)); err != nil {
			return err
		}
	}
	p.m = next
	return nil
}

// remove deletes the positions of ids, or every position when all is set.
// When save fails, the held positions stay as they were.
func (p *positions) remove(ids []graph.ID, all bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := map[graph.ID]Position{}
	if !all {
		next = maps.Clone(p.m)
		if next == nil {
			next = map[graph.ID]Position{}
		}
		for _, id := range ids {
			delete(next, id)
		}
	}
	if p.save != nil {
		if err := p.save(maps.Clone(next)); err != nil {
			return err
		}
	}
	p.m = next
	return nil
}

// KeepPositions makes s start with the node positions initial and call
// save with the full set of positions after each change to them. A PUT of
// positions whose save fails answers 500 and changes nothing. It must be
// called before s serves its first request.
func (s *Server) KeepPositions(initial map[graph.ID]Position, save func(map[graph.ID]Position) error) {
	s.positions.m = maps.Clone(initial)
	s.positions.save = save
}

type positionsJSON struct {
	Positions map[graph.ID]Position `json:"positions"`
}

// positionIn has pointer fields so that a missing coordinate is told apart
// from a zero one.
type positionIn struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

func (s *Server) getPositions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, positionsJSON{s.positions.all()})
}

func (s *Server) putPositions(w http.ResponseWriter, r *http.Request) {
	in, err := readPositions(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body larger than %d bytes", MaxBodyBytes))
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.positions.put(in); err != nil {
		writeError(w, http.StatusInternalServerError, "positions not saved: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deletePositions deletes the positions of the nodes named by the query
// parameter node, or all positions with all=true. A request naming neither
// is refused, so that a client with an empty selection cannot delete every
// position by mistake.
func (s *Server) deletePositions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	nodes := q["node"]
	all := q.Get("all") == "true"
	switch {
	case q.Has("all") && q.Get("all") != "true":
		writeError(w, http.StatusBadRequest, "all must be true or left out")
		return
	case all && len(nodes) > 0:
		writeError(w, http.StatusBadRequest, "give either all=true or node, not both")
		return
	case !all && len(nodes) == 0:
		writeError(w, http.StatusBadRequest, "name the nodes whose positions to delete with node, or give all=true")
		return
	}
	ids := make([]graph.ID, 0, len(nodes))
	for _, n := range nodes {
		if n == "" {
			writeError(w, http.StatusBadRequest, "node must not be empty")
			return
		}
		ids = append(ids, graph.ID(n))
	}
	if err := s.positions.remove(ids, all); err != nil {
		writeError(w, http.StatusInternalServerError, "positions not saved: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readPositions reads a positions document and checks every entry, so that
// a request either stores all its positions or none.
func readPositions(body io.Reader) (map[graph.ID]Position, error) {
	var doc struct {
		Positions map[graph.ID]positionIn `json:"positions"`
	}
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("read positions: %w", err)
	}
	if dec.More() {
		return nil, errors.New("read positions: more than one JSON value in the body")
	}
	if doc.Positions == nil {
		return nil, errors.New("the body must carry the object positions")
	}
	out := make(map[graph.ID]Position, len(doc.Positions))
	for id, p := range doc.Positions {
		if id == "" {
			return nil, errors.New("a position needs a node ID")
		}
		if p.X == nil || p.Y == nil {
			return nil, fmt.Errorf("position of %q needs both x and y", id)
		}
		if !finite(*p.X) || !finite(*p.Y) {
			return nil, fmt.Errorf("position of %q is not finite", id)
		}
		out[id] = Position{*p.X, *p.Y}
	}
	return out, nil
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }
