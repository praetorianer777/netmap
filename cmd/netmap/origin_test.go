package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestLocalMachineRefusesCrossOriginChanges(t *testing.T) {
	req.Verifies(t, "NETMAP-R114")
	srv := newTestServer(t)
	post := func(host string, header map[string]string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/locations", strings.NewReader(`{"name":"Lab `+host+`","level":"region"}`))
		r.Host = host
		r.Header.Set("Content-Type", "application/json")
		for k, v := range header {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		return rec.Code
	}

	for _, c := range []struct {
		host   string
		header map[string]string
	}{
		{"evil.example:8080", nil},
		{"evil.example:8080", map[string]string{"Origin": "http://evil.example:8080", "Sec-Fetch-Site": "same-origin"}},
		{"127.0.0.1:8080", map[string]string{"Origin": "http://evil.example"}},
		{"127.0.0.1:8080", map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{"localhost:8080", map[string]string{"Origin": "http://localhost:3000"}},
	} {
		if got := post(c.host, c.header); got != http.StatusForbidden {
			t.Errorf("POST /locations to %s with %v = %d, want 403", c.host, c.header, got)
		}
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/locations", nil))
	var refused struct{ Locations []json.RawMessage }
	if err := json.Unmarshal(rec.Body.Bytes(), &refused); err != nil || len(refused.Locations) != 0 {
		t.Fatalf("locations after refused changes = %s, %v; want none", rec.Body, err)
	}

	for _, c := range []struct {
		host   string
		header map[string]string
	}{
		{"127.0.0.1:8080", nil},
		{"localhost:8080", map[string]string{"Origin": "http://localhost:8080", "Sec-Fetch-Site": "same-origin"}},
		{"[::1]:8080", map[string]string{"Origin": "http://[::1]:8080"}},
	} {
		if got := post(c.host, c.header); got != http.StatusCreated {
			t.Errorf("POST /locations to %s with %v = %d, want 201", c.host, c.header, got)
		}
	}
}
