package graph

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

type typeDef struct {
	layer    Layer
	attrs    []string
	required []string
}

// defTypes defines exactly the listed node and link types; a test changes
// them to stand for a reload of the type definitions.
type defTypes struct {
	nodes, links map[string]typeDef
}

func (d *defTypes) def(name string) (typeDef, bool) {
	if t, ok := d.nodes[name]; ok {
		return t, true
	}
	t, ok := d.links[name]
	return t, ok
}

func (d *defTypes) HasNodeType(name string) bool { _, ok := d.nodes[name]; return ok }
func (d *defTypes) HasLinkType(name string) bool { _, ok := d.links[name]; return ok }
func (d *defTypes) TypeLayer(name string) (Layer, bool) {
	t, ok := d.def(name)
	return t.layer, ok
}
func (d *defTypes) AttrCheck(name, attr string) (func(string) error, bool) {
	t, ok := d.def(name)
	if !ok || !slices.Contains(t.attrs, attr) {
		return nil, false
	}
	return func(v string) error {
		if v == "bad" {
			return errors.New("bad value")
		}
		return nil
	}, true
}
func (d *defTypes) AttrEqual(name, attr string) (func(a, b string) bool, bool) {
	if _, ok := d.AttrCheck(name, attr); !ok {
		return nil, false
	}
	return func(a, b string) bool { return a == b }, true
}
func (d *defTypes) Required(name string) []string {
	t, _ := d.def(name)
	return t.required
}

func TestMisfitsAndSetType(t *testing.T) {
	defs := &defTypes{
		nodes: map[string]typeDef{
			"box":    {Physical, []string{"serial", "note"}, []string{"serial"}},
			"vm":     {Cloud, []string{"name"}, nil},
			"router": {Physical, []string{"serial", "note", "asn"}, []string{"serial"}},
		},
		links: map[string]typeDef{
			"cable": {Physical, []string{"length"}, nil},
		},
	}
	clock := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	g := New(defs)
	g.SetClock(func() time.Time { return clock })
	var records []Record
	g.OnCommit(func(r Record) { records = append(records, r) })
	val := func(name, v string) AttrValue { return AttrValue{name, Observed, v, "test"} }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(g.AddNode(Node{ID: "a", Type: "box", Layer: Physical}, val("serial", "1"), val("note", "x")))
	must(g.AddNode(Node{ID: "b", Type: "box", Layer: Physical}, val("serial", "2")))
	must(g.AddNode(Node{ID: "c", Type: "vm", Layer: Cloud}, val("name", "c")))
	must(g.AddNode(Node{ID: "d", Type: "box", Layer: Physical}, val("serial", "4")))
	must(g.AddLink(Link{ID: "l", Type: "cable", Layer: Physical, A: "a", B: "b"}, val("length", "5")))
	if m := g.Misfits(); len(m) != 0 {
		t.Fatalf("Misfits with fitting elements = %+v, want none", m)
	}

	defs.nodes["box"] = typeDef{L2, []string{"serial", "site", "hostname"}, []string{"serial", "site", "hostname"}}
	delete(defs.nodes, "vm")
	defs.links = map[string]typeDef{"wire": {Physical, nil, nil}}
	defs.nodes["cable"] = typeDef{Physical, []string{"length"}, nil}

	want := []Misfit{
		{SubjectNode, "a", "box", Physical, []Problem{
			{Kind: ProblemLayerMismatch, TypeLayer: L2},
			{Kind: ProblemMissingRequired, Attribute: "hostname"},
			{Kind: ProblemMissingRequired, Attribute: "site"},
			{Kind: ProblemUndeclaredAttribute, Attribute: "note"},
		}},
		{SubjectNode, "b", "box", Physical, []Problem{
			{Kind: ProblemLayerMismatch, TypeLayer: L2},
			{Kind: ProblemMissingRequired, Attribute: "hostname"},
			{Kind: ProblemMissingRequired, Attribute: "site"},
		}},
		{SubjectNode, "c", "vm", Cloud, []Problem{{Kind: ProblemUndefinedType}}},
		{SubjectNode, "d", "box", Physical, []Problem{
			{Kind: ProblemLayerMismatch, TypeLayer: L2},
			{Kind: ProblemMissingRequired, Attribute: "hostname"},
			{Kind: ProblemMissingRequired, Attribute: "site"},
		}},
		{SubjectLink, "l", "cable", Physical, []Problem{{Kind: ProblemUndefinedType}}},
	}
	if got := g.Misfits(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Misfits after the types changed =\n%+v\nwant\n%+v", got, want)
	}

	t.Run("a misfit that cannot take a type is left as it is", func(t *testing.T) {
		for _, tc := range []struct {
			id, typeName string
			err          error
		}{
			{"nobody", "router", ErrUnknownElement},
			{"c", "gone", ErrUndefinedType},
			{"l", "router", ErrUndefinedType},
			{"a", "wire", ErrUndefinedType},
			{"c", "router", ErrLayerMismatch},
			{"a", "box", ErrLayerMismatch},
		} {
			if err := g.SetType(ID(tc.id), tc.typeName, "user:test"); !errors.Is(err, tc.err) {
				t.Errorf("SetType(%s, %s) = %v, want %v", tc.id, tc.typeName, err, tc.err)
			}
		}
		defs.nodes["strict"] = typeDef{Physical, []string{"serial"}, []string{"serial", "asn"}}
		if err := g.SetType("a", "strict", "user:test"); !errors.Is(err, ErrUndeclaredAttribute) {
			t.Errorf("SetType to a type without the attribute note = %v, want ErrUndeclaredAttribute", err)
		}
		if err := g.SetType("b", "strict", "user:test"); !errors.Is(err, ErrMissingRequired) {
			t.Errorf("SetType to a type requiring asn = %v, want ErrMissingRequired", err)
		}
		if n, _ := g.Node("a"); n.Type != "box" {
			t.Errorf("node a has type %q after refused changes, want box", n.Type)
		}
	})

	clock = clock.Add(time.Hour)
	t.Run("a misfit can be given another type", func(t *testing.T) {
		must(g.SetType("a", "router", "user:test"))
		if n, _ := g.Node("a"); n.Type != "router" {
			t.Errorf("node a has type %q, want router", n.Type)
		}
		if v, ok := g.Attr("a", Observed, "note"); !ok || v.Value != "x" {
			t.Errorf("node a lost its value note: %+v %v", v, ok)
		}
		if l, _ := g.Link("l"); l.A != "a" {
			t.Errorf("link l = %+v, want it to end at a", l)
		}
		before := records
		must(g.SetType("a", "router", "user:test"))
		if len(records) != len(before) {
			t.Errorf("giving node a its own type recorded %+v", records[len(before):])
		}
		changes := g.Changes(clock.Add(-time.Minute), clock)
		wantChange := Change{Kind: Changed, Subject: SubjectType, At: clock, Source: "user:test", ID: "a", Old: "box", New: "router"}
		if len(changes) != 1 || changes[0] != wantChange {
			t.Errorf("Changes = %+v, want %+v", changes, wantChange)
		}
		if n, _ := g.At(clock.Add(-time.Minute)).Node("a"); n.Type != "box" {
			t.Errorf("node a before the change has type %q, want box", n.Type)
		}
	})

	t.Run("a misfit can be removed", func(t *testing.T) {
		must(g.RemoveLink("l", ""))
		must(g.RemoveNode("c", ""))
		must(g.RemoveNode("d", ""))
	})

	if got := g.Misfits(); len(got) != 1 || got[0].ID != "b" {
		t.Errorf("Misfits after the fixes = %+v, want only b", got)
	}

	replayed := New(defs)
	for _, r := range records {
		must(replayed.Replay(r))
	}
	if got, want := replayed.Misfits(), g.Misfits(); !reflect.DeepEqual(got, want) {
		t.Errorf("Misfits of the replayed graph = %+v, want %+v", got, want)
	}
	if n, _ := replayed.Node("a"); n.Type != "router" {
		t.Errorf("replayed node a has type %q, want router", n.Type)
	}
}
