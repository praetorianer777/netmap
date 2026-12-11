package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/praetorianer777/netmap/internal/req"
	"github.com/praetorianer777/netmap/internal/req/scan"
)

type fakeExciter struct {
	words      string
	scanStatus int
	scanBody   string

	mu       sync.Mutex
	scans    []map[string]any
	runFiles []string
	runForm  map[string]string
}

func (f *fakeExciter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer secret" {
		http.Error(w, `{"error":{"code":"unauthorized","message":"no"}}`, http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/NETMAP/code-tag-words":
		io.WriteString(w, f.words)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects/NETMAP/code-scans":
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		f.scans = append(f.scans, body)
		w.WriteHeader(f.scanStatus)
		io.WriteString(w, f.scanBody)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects/NETMAP/test-runs":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.runForm = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			f.runForm[k] = v[0]
		}
		for _, fh := range r.MultipartForm.File["file"] {
			f.runFiles = append(f.runFiles, fh.Filename)
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"run":{"id":"r1","state":"queued"}}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/test-runs/r1":
		io.WriteString(w, `{"run":{"id":"r1","state":"done","cases":2,"matched":1,"counts":{"passed":2,"failed":0,"skipped":0,"errored":0},"reported":[],"unreported":1}}`)
	default:
		http.NotFound(w, r)
	}
}

func uploadTo(t *testing.T, f *fakeExciter, tags []scan.Tag) (string, error) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	file := filepath.Join(t.TempDir(), "go-junit.xml")
	if err := os.WriteFile(file, []byte("<testsuites/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	c, err := newClient(srv.URL+"/", "secret")
	if err != nil {
		t.Fatal(err)
	}
	o := options{project: "NETMAP", job: "go", word: "Verifies", wait: 5 * time.Second, poll: time.Millisecond}
	t.Setenv("GITHUB_REPOSITORY", "praetorianer777/netmap")
	t.Setenv("GITHUB_SHA", "abc")
	t.Setenv("GITHUB_REF_NAME", "main")
	t.Setenv("GITHUB_SERVER_URL", "https://github.com")
	t.Setenv("GITHUB_RUN_ID", "1")
	t.Setenv("GITHUB_RUN_ATTEMPT", "1")
	ci, err := ciFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	err = upload(c, o, ci, tags, []string{file})
	if strings.Contains(logs.String(), "secret") {
		t.Error("the log shows the token")
	}
	return logs.String(), err
}

var someTags = []scan.Tag{
	{Path: "a_test.go", Line: 3, Key: "NETMAP-R1"},
	{Path: "b_test.go", Line: 7, Key: "OTHER-R2"},
}

func TestUploadReadsTheWrappedTagWords(t *testing.T) {
	req.Verifies(t, "NETMAP-R123")
	f := &fakeExciter{
		words:      `{"words":{"implements":["Implements"],"verifies":["verifies","Verifies"],"projectKeys":["NETMAP"],"updatedAt":null}}`,
		scanStatus: http.StatusCreated,
		scanBody:   `{"scan":{"id":"s1","tags":1,"linked":1,"unreported":0,"reported":[]}}`,
	}
	logs, err := uploadTo(t, f, someTags)
	if err != nil {
		t.Fatalf("upload: %v\n%s", err, logs)
	}
	if len(f.scans) != 1 {
		t.Fatalf("got %d code scans, want 1\n%s", len(f.scans), logs)
	}
	tags := f.scans[0]["tags"].([]any)
	if len(tags) != 1 {
		t.Fatalf("sent tags %v, want only the NETMAP one", tags)
	}
	tag := tags[0].(map[string]any)
	if tag["word"] != "Verifies" || tag["key"] != "NETMAP-R1" || tag["path"] != "a_test.go" || tag["line"] != 3.0 {
		t.Errorf("sent tag %v", tag)
	}
	if len(f.runFiles) != 1 || f.runForm["job"] != "go" || f.runForm["branch"] != "main" {
		t.Errorf("test run form %v, files %v", f.runForm, f.runFiles)
	}
	fileURL, _ := f.scans[0]["fileUrl"].(string)
	if want := "https://github.com/praetorianer777/netmap/blob/{commit}/{path}#L{line}"; fileURL != want {
		t.Errorf("sent fileUrl %q, want %q", fileURL, want)
	}
	if u, err := url.Parse(fileURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		t.Errorf("sent fileUrl %q is no http or https link", fileURL)
	}
	for _, p := range []string{"{commit}", "{path}", "{line}"} {
		if !strings.Contains(fileURL, p) {
			t.Errorf("sent fileUrl %q lacks %s", fileURL, p)
		}
	}
	for _, want := range []string{"OTHER-R2", "matched:    1", "code scan s1: 1 tags, 1 linked"} {
		if !strings.Contains(logs, want) {
			t.Errorf("the log lacks %q:\n%s", want, logs)
		}
	}
}

func TestUploadSkipsTheScanWithoutVerifiesWords(t *testing.T) {
	req.Verifies(t, "NETMAP-R123")
	f := &fakeExciter{words: `{"words":{"implements":[],"verifies":[],"projectKeys":["NETMAP"],"updatedAt":null}}`}
	logs, err := uploadTo(t, f, someTags)
	if err != nil {
		t.Fatalf("a missing tag word should only warn, got %v\n%s", err, logs)
	}
	if len(f.scans) != 0 {
		t.Errorf("sent %d code scans without a verifies word", len(f.scans))
	}
	if len(f.runFiles) != 1 {
		t.Errorf("test run files %v, want one", f.runFiles)
	}
	if !strings.Contains(logs, "project administrator must set the tag words") || !strings.Contains(logs, `"Verifies"`) {
		t.Errorf("the log does not tell what to set:\n%s", logs)
	}
}

func TestUploadSendsTheTestRunAfterARefusedScanAndPrintsTheError(t *testing.T) {
	req.Verifies(t, "NETMAP-R123")
	f := &fakeExciter{
		words:      `{"words":{"implements":[],"verifies":["Verifies"],"projectKeys":["NETMAP"],"updatedAt":null}}`,
		scanStatus: http.StatusUnprocessableEntity,
		scanBody:   `{"error":{"code":"validation_failed","message":"Some fields need attention.","fields":{"tags[0].word":"not a word of the project","fileUrl":"must hold {path}"},"position":4,"requestId":"req-77"}}`,
	}
	logs, err := uploadTo(t, f, someTags)
	if err == nil {
		t.Fatalf("a refused scan should fail the upload\n%s", logs)
	}
	if len(f.runFiles) != 1 {
		t.Errorf("the test run was not uploaded after the refused scan: files %v", f.runFiles)
	}
	msg := err.Error()
	for _, want := range []string{"422", "validation_failed", "Some fields need attention.", "field fileUrl: must hold {path}", "field tags[0].word: not a word of the project", "position: 4", "request ID: req-77"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the error lacks %q:\n%s", want, msg)
		}
	}
	if !strings.Contains(logs, "matched:    1") {
		t.Errorf("the test run result is not printed:\n%s", logs)
	}
}
