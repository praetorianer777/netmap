package types

import (
	"reflect"
	"testing"
)

func TestLinkTypeEnds(t *testing.T) {
	file := func(kind, ends string) map[string]string {
		return map[string]string{"l2/cable.yaml": `
types:
  - name: cable
    kind: ` + kind + `
    layer: physical
    attributes: [{name: a-port}, {name: b-port}, {name: a-label}, {name: b-label}]
    identity: [a-port, b-port]
    ends: ` + ends + "\n"}
	}

	rejected := []struct{ name, kind, ends, mention string }{
		{"node type", "node", "{a: [a-port], b: [b-port]}", "only link types"},
		{"lists of different length", "link", "{a: [a-port, a-label], b: [b-port]}", "a names 2 attributes, b names 1"},
		{"no attributes", "link", "{a: [], b: []}", "a names 0 attributes"},
		{"undeclared attribute", "link", "{a: [a-port], b: [c-port]}", `"c-port" is not a declared attribute`},
		{"attribute named twice", "link", "{a: [a-port, a-label], b: [b-port, a-port]}", `"a-port" is named twice`},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			wantErr(t, loadErr(t, file(tc.kind, tc.ends)), ErrInvalidEnds, "l2/cable.yaml", `"cable"`, tc.mention)
		})
	}

	t.Run("pairs in file order", func(t *testing.T) {
		r, err := Load(mapFS(file("link", "{a: [a-port, a-label], b: [b-port, b-label]}")))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := r.LinkType("cable")
		if want := [][2]string{{"a-port", "b-port"}, {"a-label", "b-label"}}; !reflect.DeepEqual(got.Ends, want) {
			t.Fatalf("Ends = %q; want %q", got.Ends, want)
		}
	})

	t.Run("built-in links declare their ends", func(t *testing.T) {
		r, err := Builtin()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"ethernet-link", "bgp-session", "vxlan-tunnel"} {
			if l, _ := r.LinkType(name); len(l.Ends) == 0 {
				t.Errorf("%s has no ends", name)
			}
		}
	})
}
