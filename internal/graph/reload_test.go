package graph

import (
	"errors"
	"slices"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

// declaredTypes defines the listed node and link types, each declaring the
// listed attributes.
type declaredTypes struct {
	anyTypes
	nodes, links map[string][]string
}

func (d declaredTypes) HasNodeType(name string) bool { _, ok := d.nodes[name]; return ok }
func (d declaredTypes) HasLinkType(name string) bool { _, ok := d.links[name]; return ok }
func (d declaredTypes) AttrCheck(typeName, attr string) (func(string) error, bool) {
	attrs, ok := d.nodes[typeName]
	if !ok {
		attrs = d.links[typeName]
	}
	if !slices.Contains(attrs, attr) {
		return nil, false
	}
	return func(string) error { return nil }, true
}

// reloadable is a Types whose definitions a test replaces, as types.Live
// does when the type folder is reloaded.
type reloadable struct{ Types }

func TestReloadedTypesApplyToExistingGraph(t *testing.T) {
	req.Verifies(t, "NETMAP-R76")

	before := declaredTypes{
		nodes: map[string][]string{"router": {"serial"}, "switch": {"serial"}, "server": {"hostname"}},
		links: map[string][]string{"cable": {"label"}, "fibre": {"label"}},
	}
	after := declaredTypes{
		nodes: map[string][]string{"l2-switch": {"serial"}, "server": {"fqdn"}, "firewall": {"serial"}, "fibre": {"label"}},
		links: map[string][]string{"cable": {"label"}},
	}
	types := &reloadable{before}
	g := New(types)
	mustAddNode(t, g, Node{ID: "r1", Type: "router", Layer: Physical})
	mustAddNode(t, g, Node{ID: "s1", Type: "switch", Layer: Physical})
	mustAddNode(t, g, Node{ID: "h1", Type: "server", Layer: Physical})
	mustAddLink(t, g, Link{ID: "c1", Type: "cable", Layer: Physical, A: "r1", B: "s1"})
	mustAddLink(t, g, Link{ID: "f1", Type: "fibre", Layer: Physical, A: "s1", B: "h1"})
	if nodes, links := g.UndefinedTypes(); len(nodes)+len(links) != 0 {
		t.Fatalf("before the reload: got undefined %v, %v, want none", nodes, links)
	}

	types.Types = after

	t.Run("existing elements of removed or renamed types are reported", func(t *testing.T) {
		nodes, links := g.UndefinedTypes()
		if got, want := nodeIDs(nodes), []ID{"r1", "s1"}; !slices.Equal(got, want) {
			t.Errorf("nodes: got %v, want %v", got, want)
		}
		if got, want := linkIDs(links), []ID{"f1"}; !slices.Equal(got, want) {
			t.Errorf("links: got %v, want %v", got, want)
		}
		if _, ok := g.Node("r1"); !ok {
			t.Error("reported node r1 is no longer in the graph")
		}
	})

	t.Run("later changes are checked against the reloaded types", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			change func() error
			want   error
		}{
			{"node of a removed type", func() error {
				return g.AddNode(Node{ID: "r2", Type: "router", Layer: Physical})
			}, ErrUndefinedType},
			{"node of a type's old name", func() error {
				return g.AddNode(Node{ID: "s2", Type: "switch", Layer: Physical})
			}, ErrUndefinedType},
			{"link of a type that became a node type", func() error {
				return g.AddLink(Link{ID: "f2", Type: "fibre", Layer: Physical, A: "s1", B: "h1"})
			}, ErrUndefinedType},
			{"attribute the reloaded type no longer declares", func() error {
				return g.SetAttr("h1", Intended, "hostname", "web1", "user:alice")
			}, ErrUndeclaredAttribute},
			{"attribute of an element whose type was removed", func() error {
				return g.SetAttr("r1", Intended, "serial", "S1", "user:alice")
			}, ErrUndeclaredAttribute},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := tc.change(); !errors.Is(err, tc.want) {
					t.Fatalf("got %v, want %v", err, tc.want)
				}
			})
		}

		mustAddNode(t, g, Node{ID: "fw1", Type: "firewall", Layer: Physical})
		mustAddNode(t, g, Node{ID: "s2", Type: "l2-switch", Layer: Physical})
		mustAddLink(t, g, Link{ID: "c2", Type: "cable", Layer: Physical, A: "fw1", B: "s2"})
		if err := g.SetAttr("h1", Intended, "fqdn", "web1.example.net", "user:alice"); err != nil {
			t.Fatalf("attribute the reloaded type declares: %v", err)
		}
		if nodes, links := g.UndefinedTypes(); len(nodes) != 2 || len(links) != 1 {
			t.Errorf("after later changes: got undefined %v, %v, want r1, s1 and f1", nodes, links)
		}
	})

	t.Run("elements are no longer reported once their type is defined again", func(t *testing.T) {
		types.Types = declaredTypes{
			nodes: map[string][]string{"router": {"serial"}, "switch": {"serial"}, "l2-switch": {"serial"}, "server": {"fqdn"}, "firewall": {"serial"}},
			links: map[string][]string{"cable": {"label"}, "fibre": {"label"}},
		}
		if nodes, links := g.UndefinedTypes(); len(nodes)+len(links) != 0 {
			t.Errorf("got undefined %v, %v, want none", nodes, links)
		}
	})
}
