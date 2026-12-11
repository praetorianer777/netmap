package types

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestIdentityKeyRequired(t *testing.T) {
	req.Verifies(t, "NETMAP-R50")

	t.Run("identity missing", func(t *testing.T) {
		err := loadErr(t, map[string]string{"x.yaml": `
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{name: serial}]
`})
		wantErr(t, err, ErrMissingIdentity, "x.yaml", `"sw"`)
	})
	t.Run("identity empty list", func(t *testing.T) {
		err := loadErr(t, map[string]string{"x.yaml": `
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{name: serial}]
    identity: []
`})
		wantErr(t, err, ErrMissingIdentity, "x.yaml", `"sw"`)
	})
	t.Run("identity present", func(t *testing.T) {
		r, err := Load(fstest.MapFS{"x.yaml": {Data: []byte(`
types:
  - name: sw
    kind: node
    layer: l2
    attributes: [{name: serial}]
    identity: [serial]
`)}})
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		got, ok := r.NodeType("sw")
		if !ok || !reflect.DeepEqual(got.Identity, [][]string{{"serial"}}) {
			t.Fatalf("NodeType(sw) = %+v, %v; want identity [serial]", got, ok)
		}
	})
}

func TestIdentityKeyForms(t *testing.T) {
	load := func(t *testing.T, identity string) (*Registry, error) {
		t.Helper()
		return Load(fstest.MapFS{"x.yaml": {Data: []byte(`
types:
  - name: sw
    kind: node
    layer: physical
    attributes: [{name: serial, required: true}, {name: hostname}, {name: site}]
    identity: ` + identity + "\n")}})
	}
	accepted := []struct {
		name, identity string
		want           [][]string
	}{
		{"one key as names", "[serial]", [][]string{{"serial"}}},
		{"one key of two names", "[hostname, site]", [][]string{{"hostname", "site"}}},
		{"one key as list of lists", "[[serial]]", [][]string{{"serial"}}},
		{"several keys", "[[serial], [hostname, site]]", [][]string{{"serial"}, {"hostname", "site"}}},
		{"several keys in block style", "\n      - [serial]\n      - [hostname, site]", [][]string{{"serial"}, {"hostname", "site"}}},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			r, err := load(t, tc.identity)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			got, _ := r.NodeType("sw")
			if !reflect.DeepEqual(got.Identity, tc.want) {
				t.Fatalf("Identity = %q; want %q", got.Identity, tc.want)
			}
		})
	}
	rejected := []struct {
		name, identity string
		want           error
		mentions       []string
	}{
		{"empty second key", "[[serial], []]", ErrEmptyIdentityKey, []string{`"sw"`, "#2"}},
		{"undeclared attribute in second key", "[[serial], [hostname, rack]]", ErrUnknownIdentityKey, []string{`"sw"`, "#2", `"rack"`}},
		{"names mixed with lists", "[serial, [hostname, site]]", ErrIdentityForm, []string{"x.yaml"}},
		{"single name without list", "serial", ErrIdentityForm, []string{"x.yaml"}},
		{"lists nested too deep", "[[[serial]]]", ErrIdentityForm, []string{"x.yaml"}},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			r, err := load(t, tc.identity)
			if r != nil || err == nil {
				t.Fatalf("Load accepted identity %s", tc.identity)
			}
			wantErr(t, err, tc.want, tc.mentions...)
		})
	}
}
