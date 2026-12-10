package importer_test

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/praetorianer777/netmap/internal/importer"
	"github.com/praetorianer777/netmap/internal/req"
)

// fixedImporter gives every input the same confidence, or panics in Detect
// when panics is set, to stand for importers that break the Detect contract.
type fixedImporter struct {
	name   string
	conf   importer.Confidence
	panics bool
}

func (f fixedImporter) Name() string { return f.name }

func (f fixedImporter) Detect([]byte) importer.Confidence {
	if f.panics {
		panic("detect broke")
	}
	return f.conf
}

func (f fixedImporter) Import([]byte, string) (importer.Fragment, error) {
	return importer.Fragment{}, nil
}

func registryOf(t *testing.T, imps ...importer.Importer) *importer.Registry {
	t.Helper()
	reg := importer.NewRegistry()
	for _, imp := range imps {
		if err := reg.Register(imp); err != nil {
			t.Fatalf("Register(%s): %v", imp.Name(), err)
		}
	}
	return reg
}

func TestFormatDetection(t *testing.T) {
	req.Verifies(t, "NETMAP-R20")

	named := []struct {
		name string
		imps []importer.Importer
		want string
		conf importer.Confidence
	}{
		{"best of several", []importer.Importer{
			fixedImporter{name: "a", conf: 0.2},
			fixedImporter{name: "b", conf: 0.9},
			fixedImporter{name: "c", conf: importer.None},
		}, "b", 0.9},
		{"low confidence still recognises", []importer.Importer{
			fixedImporter{name: "a", conf: 0.01},
			fixedImporter{name: "b", conf: importer.None},
		}, "a", 0.01},
		{"above Certain counts as Certain", []importer.Importer{
			fixedImporter{name: "a", conf: 0.8},
			fixedImporter{name: "b", conf: 7},
		}, "b", importer.Certain},
		{"negative and NaN count as None", []importer.Importer{
			fixedImporter{name: "a", conf: -3},
			fixedImporter{name: "b", conf: importer.Confidence(math.NaN())},
			fixedImporter{name: "c", conf: 0.3},
		}, "c", 0.3},
		{"panicking importer counts as None", []importer.Importer{
			fixedImporter{name: "a", panics: true},
			fixedImporter{name: "b", conf: 0.4},
		}, "b", 0.4},
	}
	for _, c := range named {
		got, err := registryOf(t, c.imps...).Detect([]byte("input"))
		if err != nil {
			t.Errorf("%s: Detect: %v", c.name, err)
			continue
		}
		if got.Importer.Name() != c.want || got.Confidence != c.conf {
			t.Errorf("%s: Detect = %s at %v; want %s at %v", c.name, got.Importer.Name(), got.Confidence, c.want, c.conf)
		}
	}

	unrecognised := []struct {
		name string
		imps []importer.Importer
	}{
		{"empty registry", nil},
		{"every importer says None", []importer.Importer{
			fixedImporter{name: "a", conf: importer.None},
			fixedImporter{name: "b", conf: importer.None},
		}},
		{"only misbehaving importers", []importer.Importer{
			fixedImporter{name: "a", conf: -1},
			fixedImporter{name: "b", conf: importer.Confidence(math.NaN())},
			fixedImporter{name: "c", panics: true},
		}},
	}
	for _, c := range unrecognised {
		got, err := registryOf(t, c.imps...).Detect([]byte("input"))
		if !errors.Is(err, importer.ErrUnrecognised) {
			t.Errorf("%s: Detect = %+v, %v; want ErrUnrecognised", c.name, got, err)
		}
	}

	tied := registryOf(t,
		fixedImporter{name: "c", conf: 0.7},
		fixedImporter{name: "a", conf: 0.7},
		fixedImporter{name: "b", conf: 0.2},
		fixedImporter{name: "d", conf: 2},
		fixedImporter{name: "e", conf: importer.Certain},
	)
	_, err := tied.Detect([]byte("input"))
	var amb *importer.AmbiguousError
	if !errors.Is(err, importer.ErrAmbiguous) || !errors.As(err, &amb) {
		t.Fatalf("tie: Detect error = %v; want an *AmbiguousError", err)
	}
	if want := []string{"d", "e"}; !reflect.DeepEqual(amb.Candidates, want) || amb.Confidence != importer.Certain {
		t.Errorf("tie: candidates %q at %v; want %q at Certain", amb.Candidates, amb.Confidence, want)
	}

	var ranked []string
	for _, m := range tied.Ranked([]byte("input")) {
		ranked = append(ranked, m.Importer.Name())
	}
	if want := []string{"d", "e", "a", "c", "b"}; !reflect.DeepEqual(ranked, want) {
		t.Errorf("Ranked names = %q; want %q", ranked, want)
	}

	got, err := importer.Detect([]byte("host core1"))
	if err != nil || got.Importer.Name() != "hosts" || got.Confidence != importer.Certain {
		t.Errorf("default Detect(host core1) = %+v, %v; want hosts at Certain", got, err)
	}
	if _, err := importer.Detect([]byte("unrelated")); !errors.Is(err, importer.ErrUnrecognised) {
		t.Errorf("default Detect(unrelated) error = %v; want ErrUnrecognised", err)
	}
}
