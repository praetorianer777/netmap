package graph

// sameValue reports whether a and b denote the same value of attribute
// name of id under the value type its type declares. Without a declaration
// the strings must match exactly.
func (g *Graph) sameValue(id ID, name, a, b string) bool {
	if equal, ok := g.types.AttrEqual(g.typeOf(id), name); ok {
		return equal(a, b)
	}
	return a == b
}
