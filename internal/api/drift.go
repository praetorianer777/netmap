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
	ID       graph.ID       `json:"id"`
	Name     string         `json:"name"`
	Intended datedValueJSON `json:"intended"`
	Observed datedValueJSON `json:"observed"`
}

type datedValueJSON struct {
	Value  string    `json:"value"`
	Source string    `json:"source"`
	At     time.Time `json:"at"`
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
		out.Drift = append(out.Drift, driftJSON{
			ID:       d.ID,
			Name:     d.Name,
			Intended: datedValueJSON{d.Intended.Value, d.Intended.Source, d.Intended.At},
			Observed: datedValueJSON{d.Observed.Value, d.Observed.Source, d.Observed.At},
		})
	}
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, out)
}
