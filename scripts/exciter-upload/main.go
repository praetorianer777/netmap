// Command exciter-upload sends the test results of a CI run to Exciter as
// JUnit, and the requirement keys tagged in the tests as a code scan.
//
//	go run ./scripts/exciter-upload -go test.json -vitest web/vitest.json -playwright web/playwright.json [-playwright web/playwright-journeys.json]
//
// It reads EXCITER_URL and EXCITER_TOKEN, and the commit, branch, repository
// and run from the GITHUB_* variables of GitHub Actions. With -dry-run it only
// writes the JUnit files and prints the tags.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/praetorianer777/netmap/internal/req/junit"
	"github.com/praetorianer777/netmap/internal/req/scan"
)

type options struct {
	root, goReport, vitest, out string
	playwright                  reports
	project, job, word          string
	dryRun                      bool
	wait                        time.Duration
	poll                        time.Duration
}

// reports is a flag that may be given several times, one report each.
type reports []string

func (r *reports) String() string { return strings.Join(*r, ",") }

func (r *reports) Set(v string) error {
	*r = append(*r, v)
	return nil
}

type ciRun struct {
	repository, commit, branch, runURL, fileURL string
}

func main() {
	log.SetFlags(0)
	var o options
	flag.StringVar(&o.root, "root", ".", "repository root")
	flag.StringVar(&o.goReport, "go", "", "go test -json output")
	flag.StringVar(&o.vitest, "vitest", "", "Vitest JSON report")
	flag.Var(&o.playwright, "playwright", "Playwright JSON report; repeat the flag for several")
	flag.StringVar(&o.out, "out", "junit", "folder for the JUnit files")
	flag.StringVar(&o.project, "project", "NETMAP", "Exciter project key")
	flag.StringVar(&o.job, "job", "", "CI job that ran the tests")
	flag.StringVar(&o.word, "word", "Verifies", "preferred verifies word, if the project lists it")
	flag.BoolVar(&o.dryRun, "dry-run", false, "write the JUnit files and print the tags, send nothing")
	flag.DurationVar(&o.wait, "wait", 10*time.Minute, "how long to wait for Exciter to process the test run")
	flag.Parse()
	o.poll = 3 * time.Second
	if err := run(o); err != nil {
		log.Fatal("exciter-upload: ", err)
	}
}

func run(o options) error {
	root, err := filepath.Abs(o.root)
	if err != nil {
		return err
	}
	files, err := writeJUnit(o, root)
	if err != nil {
		return err
	}
	tags, err := scan.Tags(root)
	if err != nil {
		return err
	}
	log.Printf("%d requirement tags in the tests", len(tags))
	if o.dryRun {
		for _, t := range tags {
			log.Printf("  %s:%d %s", t.Path, t.Line, t.Key)
		}
		return nil
	}

	c, err := newClient(os.Getenv("EXCITER_URL"), os.Getenv("EXCITER_TOKEN"))
	if err != nil {
		return err
	}
	ci, err := ciFromEnv()
	if err != nil {
		return err
	}
	return upload(c, o, ci, tags, files)
}

// upload sends the code scan and then the test run. A refused scan does not
// stop the test run; every failure is reported at the end.
func upload(c *client, o options, ci ciRun, tags []scan.Tag, files []string) error {
	log.Printf("repository %s, commit %s, branch %s, job %s, run %s", ci.repository, ci.commit, ci.branch, o.job, ci.runURL)
	var failures []error

	words, err := c.tagWords(o.project)
	switch {
	case err != nil:
		failures = append(failures, fmt.Errorf("code tag words: %w", err))
	case len(words.Verifies) == 0:
		log.Printf("WARNING: project %s has no verifies word for code tags, so the code scan is not sent. "+
			"A project administrator must set the tag words in Exciter; netmap's tests tag with req.Verifies and verifies(), "+
			"so add %q to the verifies words.", o.project, o.word)
	default:
		word := pickWord(words.Verifies, o.word)
		if err := c.codeScan(o.project, ci, word, usableTags(tags, words.ProjectKeys)); err != nil {
			failures = append(failures, err)
		}
	}

	if len(files) == 0 {
		failures = append(failures, errors.New("no test reports to upload"))
	} else if err := c.testRun(o.project, ci, o.job, files, o.wait, o.poll); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func writeJUnit(o options, root string) ([]string, error) {
	type source struct {
		path, name string
		convert    func(io.Reader) (junit.Suites, error)
	}
	sources := []source{
		{o.goReport, "go", junit.FromGo},
		{o.vitest, "vitest", func(r io.Reader) (junit.Suites, error) { return junit.FromVitest(r, root) }},
	}
	for _, p := range o.playwright {
		sources = append(sources, source{p, strings.TrimSuffix(filepath.Base(p), ".json"), func(r io.Reader) (junit.Suites, error) { return junit.FromPlaywright(r, root) }})
	}
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return nil, err
	}
	var files []string
	for _, s := range sources {
		if s.path == "" {
			continue
		}
		in, err := os.Open(s.path)
		if errors.Is(err, os.ErrNotExist) {
			log.Printf("%s: no report at %s, skipped", s.name, s.path)
			continue
		}
		if err != nil {
			return nil, err
		}
		suites, err := s.convert(in)
		in.Close()
		if err != nil {
			return nil, err
		}
		path := filepath.Join(o.out, s.name+"-junit.xml")
		var buf bytes.Buffer
		if err := junit.Write(&buf, suites); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			return nil, err
		}
		log.Printf("%s: %d tests, %d failed, %d errors, %d skipped -> %s", s.name, suites.Tests, suites.Failures, suites.Errors, suites.Skipped, path)
		files = append(files, path)
	}
	return files, nil
}

func ciFromEnv() (ciRun, error) {
	ci := ciRun{
		repository: os.Getenv("GITHUB_REPOSITORY"),
		commit:     os.Getenv("GITHUB_SHA"),
		branch:     os.Getenv("GITHUB_REF_NAME"),
	}
	if ci.repository == "" || ci.commit == "" || ci.branch == "" {
		return ci, errors.New("GITHUB_REPOSITORY, GITHUB_SHA and GITHUB_REF_NAME must be set")
	}
	server := os.Getenv("GITHUB_SERVER_URL")
	if server == "" {
		server = "https://github.com"
	}
	if id := os.Getenv("GITHUB_RUN_ID"); id != "" {
		ci.runURL = fmt.Sprintf("%s/%s/actions/runs/%s", server, ci.repository, id)
		if a := os.Getenv("GITHUB_RUN_ATTEMPT"); a != "" && a != "1" {
			ci.runURL += "/attempts/" + a
		}
	}
	ci.fileURL = fmt.Sprintf("%s/%s/blob/{commit}/{path}#L{line}", server, ci.repository)
	return ci, nil
}

type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(base, token string) (*client, error) {
	base = strings.TrimRight(base, "/")
	if base == "" || token == "" {
		return nil, errors.New("EXCITER_URL and EXCITER_TOKEN must be set")
	}
	return &client{base: base + "/api/v1", token: token, http: &http.Client{Timeout: 2 * time.Minute}}, nil
}

type apiError struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields"`
	Position  *int              `json:"position"`
	RequestID string            `json:"requestId"`
}

func (e apiError) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s", e.Code, e.Message)
	names := make([]string, 0, len(e.Fields))
	for n := range e.Fields {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(&b, "\n    field %s: %s", n, e.Fields[n])
	}
	if e.Position != nil {
		fmt.Fprintf(&b, "\n    position: %d", *e.Position)
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, "\n    request ID: %s", e.RequestID)
	}
	return b.String()
}

func (c *client) do(method, path, contentType string, body io.Reader, out any) error {
	r, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Accept", "application/json")
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error apiError `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error.Code != "" {
			return fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, e.Error)
		}
		return fmt.Errorf("%s %s: %s: %.500s", method, path, resp.Status, data)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: %w: %.500s", method, path, err, data)
	}
	return nil
}

type tagWords struct {
	Implements  []string `json:"implements"`
	Verifies    []string `json:"verifies"`
	ProjectKeys []string `json:"projectKeys"`
}

func (c *client) tagWords(project string) (tagWords, error) {
	var resp struct {
		Words tagWords `json:"words"`
	}
	if err := c.do(http.MethodGet, "/projects/"+url.PathEscape(project)+"/code-tag-words", "", nil, &resp); err != nil {
		return tagWords{}, err
	}
	w := resp.Words
	log.Printf("code tag words: implements %q, verifies %q, project keys %q", w.Implements, w.Verifies, w.ProjectKeys)
	return w, nil
}

// pickWord returns the project's verifies word that equals preferred, else
// one that equals it ignoring case, else the first: a word the project does
// not list is likely what made Exciter refuse the first scan.
func pickWord(words []string, preferred string) string {
	for _, w := range words {
		if w == preferred {
			return w
		}
	}
	for _, w := range words {
		if strings.EqualFold(w, preferred) {
			return w
		}
	}
	return words[0]
}

// usableTags drops tags whose key belongs to none of the project keys
// Exciter accepts, logging each; with no project keys it keeps all.
func usableTags(tags []scan.Tag, projectKeys []string) []scan.Tag {
	if len(projectKeys) == 0 {
		return tags
	}
	var out []scan.Tag
	for _, t := range tags {
		ok := false
		for _, p := range projectKeys {
			if t.Key == p || strings.HasPrefix(t.Key, p+"-") {
				ok = true
				break
			}
		}
		if ok {
			out = append(out, t)
		} else {
			log.Printf("WARNING: %s:%d tags %s, which belongs to none of the project keys %q; not sent", t.Path, t.Line, t.Key, projectKeys)
		}
	}
	return out
}

type codeTag struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Word string `json:"word"`
	Key  string `json:"key"`
}

func (c *client) codeScan(project string, ci ciRun, word string, tags []scan.Tag) error {
	body := struct {
		Repository string    `json:"repository"`
		Commit     string    `json:"commit"`
		Branch     string    `json:"branch"`
		FileURL    string    `json:"fileUrl"`
		Tags       []codeTag `json:"tags"`
	}{ci.repository, ci.commit, ci.branch, ci.fileURL, []codeTag{}}
	for _, t := range tags {
		body.Tags = append(body.Tags, codeTag{Path: t.Path, Line: t.Line, Word: word, Key: t.Key})
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	var resp struct {
		Scan struct {
			ID         string          `json:"id"`
			Tags       int             `json:"tags"`
			Linked     int             `json:"linked"`
			Unreported int             `json:"unreported"`
			Reported   json.RawMessage `json:"reported"`
		} `json:"scan"`
	}
	log.Printf("code scan: sending %d tags with word %q, fileUrl %s", len(body.Tags), word, ci.fileURL)
	if err := c.do(http.MethodPost, "/projects/"+url.PathEscape(project)+"/code-scans", "application/json", bytes.NewReader(data), &resp); err != nil {
		return fmt.Errorf("code scan: %w", err)
	}
	sc := resp.Scan
	log.Printf("code scan %s: %d tags, %d linked, %d unreported, reported %s", sc.ID, sc.Tags, sc.Linked, sc.Unreported, sc.Reported)
	return nil
}

type testRun struct {
	ID         string          `json:"id"`
	State      string          `json:"state"`
	Cases      json.RawMessage `json:"cases"`
	Matched    json.RawMessage `json:"matched"`
	Counts     json.RawMessage `json:"counts"`
	Reported   json.RawMessage `json:"reported"`
	Unreported json.RawMessage `json:"unreported"`
	Error      json.RawMessage `json:"error"`
}

func (c *client) testRun(project string, ci ciRun, job string, files []string, wait, poll time.Duration) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fields := [][2]string{{"repository", ci.repository}, {"commit", ci.commit}, {"branch", ci.branch}, {"job", job}, {"runUrl", ci.runURL}}
	for _, f := range fields {
		if f[1] == "" {
			continue
		}
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return err
		}
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filepath.Base(path)))
		h.Set("Content-Type", "application/xml")
		fw, err := mw.CreatePart(h)
		if err != nil {
			return err
		}
		if _, err := fw.Write(data); err != nil {
			return err
		}
	}
	if err := mw.Close(); err != nil {
		return err
	}
	var created struct {
		Run testRun `json:"run"`
	}
	if err := c.do(http.MethodPost, "/projects/"+url.PathEscape(project)+"/test-runs", mw.FormDataContentType(), &buf, &created); err != nil {
		return fmt.Errorf("test run: %w", err)
	}
	r := created.Run
	log.Printf("test run %s created with %d files, state %s", r.ID, len(files), r.State)
	deadline := time.Now().Add(wait)
	for r.State != "done" && r.State != "failed" {
		if time.Now().After(deadline) {
			return fmt.Errorf("test run %s still %s after %s", r.ID, r.State, wait)
		}
		time.Sleep(poll)
		var got struct {
			Run testRun `json:"run"`
		}
		if err := c.do(http.MethodGet, "/test-runs/"+url.PathEscape(r.ID), "", nil, &got); err != nil {
			return fmt.Errorf("test run %s: %w", r.ID, err)
		}
		r = got.Run
	}
	log.Printf("test run %s: %s", r.ID, r.State)
	log.Printf("  cases:      %s", r.Cases)
	log.Printf("  matched:    %s", r.Matched)
	log.Printf("  counts:     %s", r.Counts)
	log.Printf("  reported:   %s", r.Reported)
	log.Printf("  unreported: %s", r.Unreported)
	if r.State == "failed" {
		return fmt.Errorf("exciter could not process test run %s: %s", r.ID, r.Error)
	}
	return nil
}
