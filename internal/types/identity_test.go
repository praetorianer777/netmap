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
		if !ok || !reflect.DeepEqual(got.Identity, []string{"serial"}) {
			t.Fatalf("NodeType(sw) = %+v, %v; want identity [serial]", got, ok)
		}
	})
}
