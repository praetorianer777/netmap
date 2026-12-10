package importer

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

var (
	// ErrUnrecognised reports an input that no registered importer
	// recognises, including the case that the registry is empty.
	ErrUnrecognised = errors.New("no importer recognises the input")
	// ErrAmbiguous reports an input that several importers recognise with
	// the same highest confidence. The error Registry.Detect returns is an
	// *AmbiguousError that names them.
	ErrAmbiguous = errors.New("several importers recognise the input equally well")
)

// AmbiguousError is returned by Registry.Detect when several importers
// share the highest confidence, so that the caller can ask the user to pick
// one of Candidates instead of getting an arbitrary importer. It matches
// ErrAmbiguous under errors.Is.
type AmbiguousError struct {
	// Candidates are the names of the tied importers, sorted.
	Candidates []string
	// Confidence is the confidence they share.
	Confidence Confidence
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("%v: %s (confidence %g)", ErrAmbiguous, strings.Join(e.Candidates, ", "), float64(e.Confidence))
}

// Is reports whether target is ErrAmbiguous.
func (e *AmbiguousError) Is(target error) bool { return target == ErrAmbiguous }

// Match is an importer together with how confident it is that an input is
// in its format.
type Match struct {
	Importer   Importer
	Confidence Confidence
}

// Ranked asks every registered importer how confident it is that input is
// in its format and returns those with a confidence above None, most
// confident first and, at equal confidence, sorted by name.
//
// Ranked guards against importers that break the Detect contract, so that
// one faulty importer cannot break detection for all: a confidence above
// Certain counts as Certain, a negative or NaN confidence counts as None,
// and an importer whose Detect panics counts as None.
func (r *Registry) Ranked(input []byte) []Match {
	var out []Match
	for _, imp := range r.List() {
		if c := safeDetect(imp, input); c > None {
			out = append(out, Match{Importer: imp, Confidence: c})
		}
	}
	slices.SortStableFunc(out, func(a, b Match) int {
		return cmp.Compare(b.Confidence, a.Confidence)
	})
	return out
}

// Detect names the importer that recognises input best, for an input whose
// format the user did not name. It returns ErrUnrecognised when no
// importer gives input a confidence above None, and an *AmbiguousError
// (matching ErrAmbiguous) when several importers share the highest
// confidence. Confidences are read as Ranked reads them.
func (r *Registry) Detect(input []byte) (Match, error) {
	ranked := r.Ranked(input)
	if len(ranked) == 0 {
		return Match{}, ErrUnrecognised
	}
	best := ranked[0]
	tied := 1
	for tied < len(ranked) && ranked[tied].Confidence == best.Confidence {
		tied++
	}
	if tied > 1 {
		names := make([]string, tied)
		for i, m := range ranked[:tied] {
			names[i] = m.Importer.Name()
		}
		return Match{}, &AmbiguousError{Candidates: names, Confidence: best.Confidence}
	}
	return best, nil
}

func safeDetect(imp Importer, input []byte) (c Confidence) {
	defer func() {
		if recover() != nil {
			c = None
		}
	}()
	c = imp.Detect(input)
	switch {
	case math.IsNaN(float64(c)) || c < None:
		return None
	case c > Certain:
		return Certain
	}
	return c
}

// Detect names the importer of the default registry that recognises input
// best, as Registry.Detect does.
func Detect(input []byte) (Match, error) { return defaultRegistry.Detect(input) }
