package api

import "github.com/praetorianer777/netmap/internal/graph"

// UndefinedTypes is graph.Graph.UndefinedTypes of the served graph, safe
// to call while the Server serves.
func (s *Server) UndefinedTypes() ([]graph.Node, []graph.Link) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.g.UndefinedTypes()
}
