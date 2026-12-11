package scan

import (
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestTagsFindsEveryVerifiesCall(t *testing.T) {
	req.Verifies(t, "NETMAP-R123")
	got, err := Tags("testdata")
	if err != nil {
		t.Fatal(err)
	}
	want := []Tag{
		{Path: "pkg/a_test.go", Line: 10, Key: "DEMO-R1"},
		{Path: "pkg/a_test.go", Line: 14, Key: "DEMO-R2"},
		{Path: "pkg/a_test.go", Line: 16, Key: "DEMO-R3"},
		{Path: "pkg/a_test.go", Line: 16, Key: "DEMO-R4"},
		{Path: "web/e2e/map.e2e.ts", Line: 4, Key: "DEMO-R6"},
		{Path: "web/src/panel.test.tsx", Line: 5, Key: "DEMO-R5"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Tags(testdata)\n got %+v\nwant %+v", got, want)
	}
}
