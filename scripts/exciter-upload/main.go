// Command exciter-upload sends the test results of a CI run to Exciter as
// JUnit, and the requirement keys tagged in the tests as a code scan.
//
//	go run ./scripts/exciter-upload -go test.json -vitest web/vitest.json -playwright web/playwright.json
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
	"strings"
	"time"

	"github.com/praetorianer777/netmap/internal/req/junit"
	"github.com/praetorianer777/netmap/internal/req/scan"
)

type options struct {
	root, goReport, vitest, playwright, out string
	project, job, fallbackWord              string
	dryRun                                  bool
	wait                                    time.Duration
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
	flag.StringVar(&o.playwright, "playwright", "", "Playwright JSON report")
	flag.StringVar(&o.out, "out", "junit", "folder for the JUnit files")
	flag.StringVar(&o.project, "project", "NETMAP", "Exciter project key")
	flag.StringVar(&o.job, "job", "", "CI job that ran the tests")
	flag.StringVar(&o.fallbackWord, "word", "verifies", "tag word to use when Exciter names none")
	flag.BoolVar(&o.dryRun, "dry-run", false, "write the JUnit files and print the tags, send nothing")
	flag.DurationVar(&o.wait, "wait", 10*time.Minute, "how long to wait for Exciter to process the test run")
	flag.Parse()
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

	c, err := newClient()
	if err != nil {
		return err
	}
	ci, err := ciFromEnv()
	if err != nil {
		return err
	}
	log.Printf("repository %s, commit %s, branch %s, job %s, run %s", ci.repository, ci.commit, ci.branch, o.job, ci.runURL)

	word := c.verifiesWord(o.project, o.fallbackWord)
	if err := c.codeScan(o.project, ci, word, tags); err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("no test reports to upload")
	}
	return c.testRun(o.project, ci, o.job, files, o.wait)
}

func writeJUnit(o options, root string) ([]string, error) {
	type source struct {
		path, name string
		convert    func(io.Reader) (junit.Suites, error)
	}
	sources := []source{
		{o.goReport, "go", junit.FromGo},
		{o.vitest, "vitest", func(r io.Reader) (junit.Suites, error) { return junit.FromVitest(r, root) }},
		{o.playwright, "playwright", func(r io.Reader) (junit.Suites, error) { return junit.FromPlaywright(r, root) }},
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
	ci.fileURL = fmt.Sprintf("%s/%s/blob/%s/", server, ci.repository, ci.commit)
	return ci, nil
}

type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient() (*client, error) {
	base := strings.TrimRight(os.Getenv("EXCITER_URL"), "/")
	token := os.Getenv("EXCITER_TOKEN")
	if base == "" || token == "" {
		return nil, errors.New("EXCITER_URL and EXCITER_TOKEN must be set")
	}
	return &client{base: base + "/api/v1", token: token, http: &http.Client{Timeout: 2 * time.Minute}}, nil
}

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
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
		var e apiError
		if json.Unmarshal(data, &e) == nil && e.Error.Code != "" {
			return fmt.Errorf("%s %s: %s: %s: %s", method, path, resp.Status, e.Error.Code, e.Error.Message)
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

func (c *client) verifiesWord(project, fallback string) string {
	var words struct {
		Implements []string `json:"implements"`
		Verifies   []string `json:"verifies"`
	}
	if err := c.do(http.MethodGet, "/projects/"+url.PathEscape(project)+"/code-tag-words", "", nil, &words); err != nil {
		log.Printf("code tag words: %v; using %q", err, fallback)
		return fallback
	}
	log.Printf("code tag words: implements %q, verifies %q", words.Implements, words.Verifies)
	if len(words.Verifies) == 0 {
		log.Printf("Exciter names no verifies word; using %q", fallback)
		return fallback
	}
	for _, w := range words.Verifies {
		if strings.EqualFold(w, fallback) {
			return w
		}
	}
	return words.Verifies[0]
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
	var resp json.RawMessage
	if err := c.do(http.MethodPost, "/projects/"+url.PathEscape(project)+"/code-scans", "application/json", bytes.NewReader(data), &resp); err != nil {
		return fmt.Errorf("code scan: %w", err)
	}
	log.Printf("code scan with %d tags (word %q, fileUrl %s) accepted: %s", len(body.Tags), word, ci.fileURL, resp)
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

func (c *client) testRun(project string, ci ciRun, job string, files []string, wait time.Duration) error {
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
		time.Sleep(3 * time.Second)
		var got struct {
			Run *testRun `json:"run"`
			testRun
		}
		if err := c.do(http.MethodGet, "/test-runs/"+url.PathEscape(r.ID), "", nil, &got); err != nil {
			return fmt.Errorf("test run %s: %w", r.ID, err)
		}
		if got.Run != nil {
			r = *got.Run
		} else {
			r = got.testRun
		}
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
