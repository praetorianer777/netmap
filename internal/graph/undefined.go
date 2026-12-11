package graph

// UndefinedTypes returns the nodes whose type is not a node type and the
// links whose type is not a link type of the graph's Types, each ordered by
// ID. Such elements can only come from a stored history or from types that
// were reloaded since the elements were added, such as a type that was
// removed or renamed.
func (g *Graph) UndefinedTypes() (nodes []Node, links []Link) {
	for _, n := range g.Nodes() {
		if !g.types.HasNodeType(n.Type) {
			nodes = append(nodes, n)
		}
	}
	for _, l := range g.Links() {
		if !g.types.HasLinkType(l.Type) {
			links = append(links, l)
		}
	}
	return nodes, links
}
