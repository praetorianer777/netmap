package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
}

func (p *positions) all() map[graph.ID]Position {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[graph.ID]Position, len(p.m))
	for id, pos := range p.m {
		out[id] = pos
	}
	return out
}

func (p *positions) put(in map[graph.ID]Position) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.m == nil {
		p.m = make(map[graph.ID]Position, len(in))
	}
	for id, pos := range in {
		p.m[id] = pos
	}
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
	s.positions.put(in)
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
