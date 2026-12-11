// Package junit turns the JSON reports of `go test -json`, Vitest and
// Playwright into JUnit XML. Every test case that proves a requirement carries
// the key twice: as <property name="requirement" value="KEY"/> and as the
// line "netmap-requirement: KEY" in its system-out.
package junit

import (
	"bufio"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

// Marker is the log line req.Verifies and verifies() write for each key.
const Marker = "netmap-requirement: "

var markerKey = regexp.MustCompile(Marker + `([A-Za-z0-9_-]+)`)

// Suites is a JUnit document: one suite per Go package or test file.
type Suites struct {
	XMLName  xml.Name `xml:"testsuites"`
	Name     string   `xml:"name,attr,omitempty"`
	Tests    int      `xml:"tests,attr"`
	Failures int      `xml:"failures,attr"`
	Errors   int      `xml:"errors,attr"`
	Skipped  int      `xml:"skipped,attr"`
	Suites   []Suite  `xml:"testsuite"`
}

type Suite struct {
	Name     string `xml:"name,attr"`
	Tests    int    `xml:"tests,attr"`
	Failures int    `xml:"failures,attr"`
	Errors   int    `xml:"errors,attr"`
	Skipped  int    `xml:"skipped,attr"`
	Time     string `xml:"time,attr"`
	Cases    []Case `xml:"testcase"`
}

// Case is one test with its outcome; Properties lists the requirements it proves.
type Case struct {
	Name       string      `xml:"name,attr"`
	Classname  string      `xml:"classname,attr"`
	File       string      `xml:"file,attr,omitempty"`
	Time       string      `xml:"time,attr"`
	Properties *Properties `xml:"properties,omitempty"`
	Failure    *Outcome    `xml:"failure,omitempty"`
	Error      *Outcome    `xml:"error,omitempty"`
	Skipped    *Outcome    `xml:"skipped,omitempty"`
	SystemOut  string      `xml:"system-out,omitempty"`
}

type Properties struct {
	Property []Property `xml:"property"`
}

type Property struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

// Outcome describes a failure, an error or a skip.
type Outcome struct {
	Message string `xml:"message,attr,omitempty"`
	Text    string `xml:",chardata"`
}

type result int

const (
	passed result = iota
	failed
	skipped
	errored
)

type testCase struct {
	suite, name, file string
	seconds           float64
	result            result
	message           string
	output            string
	keys              []string
}

// Write encodes suites as an indented JUnit document.
func Write(w io.Writer, s Suites) error {
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(s); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

func build(name string, cases []testCase) Suites {
	all := Suites{Name: name}
	index := map[string]int{}
	for _, c := range cases {
		i, ok := index[c.suite]
		if !ok {
			i = len(all.Suites)
			index[c.suite] = i
			all.Suites = append(all.Suites, Suite{Name: c.suite})
		}
		s := &all.Suites[i]
		jc := Case{Name: c.name, Classname: c.suite, File: c.file, Time: seconds(c.seconds)}
		out := c.output
		keys := unique(append(append([]string{}, c.keys...), markerKeys(out)...))
		if len(keys) > 0 {
			jc.Properties = &Properties{}
			for _, k := range keys {
				jc.Properties.Property = append(jc.Properties.Property, Property{Name: "requirement", Value: k})
				if !strings.Contains(out, Marker+k) {
					out += Marker + k + "\n"
				}
			}
		}
		jc.SystemOut = out
		s.Tests++
		all.Tests++
		switch c.result {
		case failed:
			jc.Failure = &Outcome{Message: c.message, Text: out}
			s.Failures++
			all.Failures++
		case errored:
			jc.Error = &Outcome{Message: c.message, Text: out}
			s.Errors++
			all.Errors++
		case skipped:
			jc.Skipped = &Outcome{Message: c.message}
			s.Skipped++
			all.Skipped++
		}
		s.Cases = append(s.Cases, jc)
	}
	for i := range all.Suites {
		var t float64
		for _, c := range cases {
			if c.suite == all.Suites[i].Name {
				t += c.seconds
			}
		}
		all.Suites[i].Time = seconds(t)
	}
	return all
}

func seconds(s float64) string { return fmt.Sprintf("%.3f", s) }

func markerKeys(s string) []string {
	var keys []string
	for _, m := range markerKey.FindAllStringSubmatch(s, -1) {
		keys = append(keys, m[1])
	}
	return keys
}

func unique(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

type goEvent struct {
	Action  string
	Package string
	Test    string
	Elapsed float64
	Output  string
}

// FromGo converts `go test -json` output. A test without a final pass, fail
// or skip, for example after a panic or timeout, counts as an error. A
// package that fails without a failing test, for example because it does not
// build, appears as a failed case named "package".
func FromGo(r io.Reader) (Suites, error) {
	type state struct {
		testCase
		done bool
	}
	var order []string
	tests := map[string]*state{}
	pkgOut := map[string]*strings.Builder{}
	pkgFailed := map[string]bool{}
	var pkgs []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var e goEvent
		if err := json.Unmarshal(line, &e); err != nil {
			return Suites{}, fmt.Errorf("go test -json: %w", err)
		}
		if e.Package == "" {
			continue
		}
		if _, ok := pkgOut[e.Package]; !ok {
			pkgOut[e.Package] = &strings.Builder{}
			pkgs = append(pkgs, e.Package)
		}
		if e.Test == "" {
			switch e.Action {
			case "output":
				pkgOut[e.Package].WriteString(e.Output)
			case "fail":
				pkgFailed[e.Package] = true
			}
			continue
		}
		id := e.Package + "\x00" + e.Test
		t, ok := tests[id]
		if !ok {
			t = &state{testCase: testCase{suite: e.Package, name: e.Test, result: errored, message: "the test did not finish"}}
			tests[id] = t
			order = append(order, id)
		}
		switch e.Action {
		case "output":
			t.output += e.Output
		case "pass", "fail", "skip":
			t.done = true
			t.seconds = e.Elapsed
			t.message = ""
			t.result = map[string]result{"pass": passed, "fail": failed, "skip": skipped}[e.Action]
			if t.result == failed {
				t.message = "failed"
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Suites{}, err
	}
	var cases []testCase
	failedIn := map[string]bool{}
	for _, id := range order {
		c := tests[id].testCase
		if c.result != passed && c.result != skipped {
			failedIn[c.suite] = true
		}
		cases = append(cases, c)
	}
	for _, p := range pkgs {
		if pkgFailed[p] && !failedIn[p] {
			cases = append(cases, testCase{suite: p, name: "package", result: failed, message: "the package failed", output: pkgOut[p].String()})
		}
	}
	return build("go", cases), nil
}

type vitestReport struct {
	TestResults []struct {
		Name             string
		Status           string
		Message          string
		AssertionResults []struct {
			FullName        string
			Status          string
			Duration        float64
			FailureMessages []string
			Meta            struct {
				Requirements []string
			}
		}
	}
}

// FromVitest converts a Vitest JSON report. root is the repository root;
// file paths are made relative to it.
func FromVitest(r io.Reader, root string) (Suites, error) {
	var rep vitestReport
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return Suites{}, fmt.Errorf("vitest report: %w", err)
	}
	var cases []testCase
	for _, f := range rep.TestResults {
		file := relative(root, f.Name)
		anyFailed := false
		for _, a := range f.AssertionResults {
			c := testCase{suite: file, file: file, name: a.FullName, seconds: a.Duration / 1000, keys: a.Meta.Requirements}
			switch a.Status {
			case "passed":
				c.result = passed
			case "failed":
				c.result = failed
				c.message = "failed"
				c.output = strings.Join(a.FailureMessages, "\n")
				anyFailed = true
			default:
				c.result = skipped
				c.message = a.Status
			}
			cases = append(cases, c)
		}
		if f.Status == "failed" && !anyFailed {
			cases = append(cases, testCase{suite: file, file: file, name: "file", result: failed, message: "the test file failed", output: f.Message})
		}
	}
	return build("vitest", cases), nil
}

type pwSuite struct {
	Title  string
	File   string
	Specs  []pwSpec
	Suites []pwSuite
}

type pwSpec struct {
	Title string
	File  string
	Tests []struct {
		ProjectName string
		Annotations []pwAnnotation
		Results     []struct {
			Status      string
			Duration    float64
			Errors      []struct{ Message string }
			Stdout      []struct{ Text string }
			Annotations []pwAnnotation
		}
	}
}

type pwAnnotation struct {
	Type        string
	Description string
}

// FromPlaywright converts a Playwright JSON report. root is the repository
// root; file paths are made relative to it. A test proves a requirement with
// an annotation of type "netmap-requirement".
func FromPlaywright(r io.Reader, root string) (Suites, error) {
	var rep struct {
		Config struct{ RootDir string }
		Suites []pwSuite
	}
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return Suites{}, fmt.Errorf("playwright report: %w", err)
	}
	var cases []testCase
	var walk func(s pwSuite, titles []string)
	walk = func(s pwSuite, titles []string) {
		for _, sp := range s.Specs {
			file := relative(root, filepath.Join(rep.Config.RootDir, sp.File))
			name := strings.Join(append(append([]string{}, titles...), sp.Title), " › ")
			for _, t := range sp.Tests {
				c := testCase{suite: file, file: file, name: name, result: skipped, message: "skipped"}
				if len(sp.Tests) > 1 && t.ProjectName != "" {
					c.name += " [" + t.ProjectName + "]"
				}
				anns := t.Annotations
				var out strings.Builder
				for _, res := range t.Results {
					anns = append(anns, res.Annotations...)
					c.seconds += res.Duration / 1000
				}
				if n := len(t.Results); n > 0 {
					last := t.Results[n-1]
					for _, o := range last.Stdout {
						out.WriteString(o.Text)
					}
					switch last.Status {
					case "passed":
						c.result, c.message = passed, ""
					case "skipped":
						c.result, c.message = skipped, "skipped"
					default:
						c.result, c.message = failed, last.Status
						for _, e := range last.Errors {
							out.WriteString(e.Message + "\n")
						}
					}
				}
				for _, a := range anns {
					if a.Type == "netmap-requirement" {
						c.keys = append(c.keys, a.Description)
					}
				}
				c.output = out.String()
				cases = append(cases, c)
			}
		}
		for _, sub := range s.Suites {
			walk(sub, append(append([]string{}, titles...), sub.Title))
		}
	}
	for _, s := range rep.Suites {
		walk(s, nil)
	}
	return build("playwright", cases), nil
}

func relative(root, path string) string {
	if root != "" && filepath.IsAbs(path) {
		if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
			path = rel
		}
	}
	return filepath.ToSlash(path)
}
