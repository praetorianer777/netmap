package types

import (
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestTypeLoaderChecksIdentityKeys(t *testing.T) {
	req.Verifies(t, "NETMAP-R89")

	file := func(attrs, identity string) map[string]string {
		return map[string]string{"wan/edge.yaml": `
types:
  - name: edge
    kind: node
    layer: overlay
    attributes: ` + attrs + `
    identity: ` + identity + "\n"}
	}

	rejected := []struct {
		name, attrs, identity string
		want                  error
		mentions              []string
	}{
		{
			"optional attribute in the only key",
			"[{name: serial, required: false}]", "[serial]",
			ErrOptionalIdentityAttribute, []string{"wan/edge.yaml", `"edge"`, "#1 [serial]", `"serial"`},
		},
		{
			"optional attribute in the first of two keys",
			"[{name: hostname, required: true}, {name: site, required: false}, {name: serial}]", "[[hostname, site], [serial]]",
			ErrOptionalIdentityAttribute, []string{`"edge"`, "#1 [hostname site]", `"site"`},
		},
		{
			"same key twice",
			"[{name: serial, required: true}]", "[[serial], [serial]]",
			ErrRedundantIdentityKey, []string{"wan/edge.yaml", `"edge"`, "#1 [serial]", "#2 [serial]"},
		},
		{
			"later key contains an earlier one",
			"[{name: serial, required: true}, {name: site}]", "[[serial], [site, serial]]",
			ErrRedundantIdentityKey, []string{`"edge"`, "#1 [serial]", "#2 [site serial]"},
		},
		{
			"later key is part of an earlier one",
			"[{name: hostname}, {name: site}, {name: serial}]", "[[serial], [hostname, site], [site]]",
			ErrRedundantIdentityKey, []string{`"edge"`, "#2 [hostname site]", "#3 [site]"},
		},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			err := loadErr(t, file(tc.attrs, tc.identity))
			wantErr(t, err, tc.want, tc.mentions...)
		})
	}

	accepted := []struct{ name, attrs, identity string }{
		{"required attributes in the first key", "[{name: serial, required: true}]", "[serial]"},
		{"unmarked attributes in the first key", "[{name: hostname}, {name: site}]", "[hostname, site]"},
		{"optional attribute in a later key", "[{name: serial, required: true}, {name: hostname, required: false}]", "[[serial], [hostname]]"},
		{"overlapping keys", "[{name: serial}, {name: hostname}, {name: site}]", "[[serial, site], [hostname, site]]"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Load(mapFS(file(tc.attrs, tc.identity))); err != nil {
				t.Fatalf("Load: %v", err)
			}
		})
	}

	t.Run("built-in types pass the check", func(t *testing.T) {
		if _, err := Builtin(); err != nil {
			t.Fatalf("Builtin: %v", err)
		}
	})
}
