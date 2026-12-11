package api

import (
	"net/http"
	"time"

	"github.com/praetorianer777/netmap/internal/graph"
)

type driftReportJSON struct {
	Drift []driftJSON `json:"drift"`
}

type driftJSON struct {
	ID   graph.ID `json:"id"`
	Name string   `json:"name"`
	// Intended is nil when a malformed observed value has no intended
	// value beside it.
	Intended *datedValueJSON `json:"intended,omitempty"`
	Observed datedValueJSON  `json:"observed"`
}

type datedValueJSON struct {
	Value  string    `json:"value"`
	Source string    `json:"source"`
	At     time.Time `json:"at"`
	// Malformed is why the value does not match its value type.
	Malformed string `json:"malformed,omitempty"`
}

// datedValue must be called with mu held.
func (s *Server) datedValue(id graph.ID, name string, state graph.State, v graph.Value) datedValueJSON {
	return datedValueJSON{v.Value, v.Source, v.At, s.g.Malformed(id, state, name)}
}

func (s *Server) getDrift(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var q graph.DriftQuery
	for _, v := range query["element"] {
		q.Elements = append(q.Elements, graph.ID(v))
	}
	for _, v := range query["layer"] {
		l, err := graph.ParseLayer(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "parameter layer: "+err.Error())
			return
		}
		q.Layers = append(q.Layers, l)
	}
	q.Attrs = query["attr"]

	out := driftReportJSON{Drift: []driftJSON{}}
	s.mu.RLock()
	for _, d := range s.g.DriftOf(q) {
		dj := driftJSON{ID: d.ID, Name: d.Name, Observed: s.datedValue(d.ID, d.Name, graph.Observed, d.Observed)}
		if d.Intended.Source != "" {
			in := s.datedValue(d.ID, d.Name, graph.Intended, d.Intended)
			dj.Intended = &in
		}
		out.Drift = append(out.Drift, dj)
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}
