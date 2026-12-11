package types

import (
	"errors"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestTypeLoadReportsEveryInvalidFile(t *testing.T) {
	req.Verifies(t, "NETMAP-R68")

	r, err := Load(mapFS(map[string]string{
		"a-broken.yaml":     "types: [not: valid",
		"b-router.yaml":     typeFile("router", "node"),
		"c/no-kind.yaml":    "types:\n  - {name: shelf, layer: optical, attributes: [{name: id}], identity: [id]}\n",
		"c/no-identity.yml": "types:\n  - {name: degree, kind: node, layer: optical, attributes: [{name: id}]}\n",
		"d/twice.yaml":      typeFile("router", "node"),
		"e/fine.yaml":       typeFile("fibre", "link"),
		"f/unknown.yaml":    "types:\n  - {name: x, kind: node, layer: l2, colour: red, attributes: [{name: id}], identity: [id]}\n",
	}))
	if err == nil {
		t.Fatalf("Load returned registry %v and no error", r)
	}
	if r != nil {
		t.Error("Load returned a registry despite invalid files")
	}
	for _, path := range []string{"a-broken.yaml", "c/no-kind.yaml", "c/no-identity.yml", "d/twice.yaml", "f/unknown.yaml"} {
		if !strings.Contains(err.Error(), path) {
			t.Errorf("error does not name %s:\n%v", path, err)
		}
	}
	for _, path := range []string{"b-router.yaml:", "e/fine.yaml"} {
		if strings.Contains(err.Error(), path) {
			t.Errorf("error names valid file %s:\n%v", path, err)
		}
	}
	for _, target := range []error{ErrUnknownKind, ErrMissingIdentity, ErrDuplicateType} {
		if !errors.Is(err, target) {
			t.Errorf("error does not wrap %v:\n%v", target, err)
		}
	}
}
