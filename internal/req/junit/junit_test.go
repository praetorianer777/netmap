package junit

import (
	"bytes"
	"encoding/xml"
	"os"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

type flat struct {
	suite, name, outcome, keys string
}

func flatten(t *testing.T, s Suites) []flat {
	t.Helper()
	var buf bytes.Buffer
	if err := Write(&buf, s); err != nil {
		t.Fatal(err)
	}
	var back Suites
	if err := xml.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatalf("the JUnit output does not parse: %v\n%s", err, buf.String())
	}
	var out []flat
	for _, su := range back.Suites {
		for _, c := range su.Cases {
			f := flat{suite: su.Name, name: c.Name, outcome: "passed"}
			switch {
			case c.Failure != nil:
				f.outcome = "failed"
			case c.Error != nil:
				f.outcome = "errored"
			case c.Skipped != nil:
				f.outcome = "skipped"
			}
			var keys []string
			if c.Properties != nil {
				for _, p := range c.Properties.Property {
					if p.Name != "requirement" {
						t.Errorf("%s: unexpected property %q", c.Name, p.Name)
					}
					keys = append(keys, p.Value)
					if !strings.Contains(c.SystemOut, Marker+p.Value) {
						t.Errorf("%s: system-out lacks %q", c.Name, Marker+p.Value)
					}
				}
			}
			f.keys = strings.Join(keys, ",")
			out = append(out, f)
		}
	}
	return out
}

func open(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func check(t *testing.T, got, want []flat) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d cases %+v, want %d %+v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("case %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestEveryTestResultBecomesAJUnitCaseCarryingItsRequirement(t *testing.T) {
	req.Verifies(t, "NETMAP-R123")

	s, err := FromGo(open(t, "go.json"))
	if err != nil {
		t.Fatal(err)
	}
	check(t, flatten(t, s), []flat{
		{"example/a", "TestPass", "passed", "DEMO-R1"},
		{"example/a", "TestFail", "failed", "DEMO-R2"},
		{"example/a", "TestSkip", "skipped", ""},
		{"example/b", "package", "failed", ""},
	})

	s, err = FromVitest(open(t, "vitest.json"), "/repo")
	if err != nil {
		t.Fatal(err)
	}
	check(t, flatten(t, s), []flat{
		{"web/src/a.test.tsx", "panel shows", "passed", "DEMO-R3"},
		{"web/src/a.test.tsx", "panel breaks", "failed", ""},
		{"web/src/a.test.tsx", "panel later", "skipped", ""},
		{"web/src/b.test.tsx", "file", "failed", ""},
	})

	s, err = FromPlaywright(open(t, "playwright.json"), "/repo")
	if err != nil {
		t.Fatal(err)
	}
	check(t, flatten(t, s), []flat{
		{"web/e2e/map.e2e.ts", "draws", "passed", "DEMO-R4"},
		{"web/e2e/map.e2e.ts", "zoom › zooms", "failed", ""},
	})
}
