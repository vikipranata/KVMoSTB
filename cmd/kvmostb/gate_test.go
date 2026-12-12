package main

/*
Gate and method tests from audit run-1: cleaned traversal spellings, 405 on
GET mutators, and the templated /login.html route.
*/

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kvmostb/internal/capture"
)

// A stream request during the dead window (device stopped) must answer 503,
// not an empty 200 multipart stream.
func TestVideoStreamDeadWindow503(t *testing.T) {
	r := &Runtime{Capture: &capture.Instance{}}
	tok, _ := sessions.newSession()
	req := httptest.NewRequest(http.MethodGet, "/api/video/stream", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok})
	rec := httptest.NewRecorder()
	r.buildRouter().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("dead-window stream -> %d, want 503", rec.Code)
	}
}

func TestGateCleansTraversalSpellings(t *testing.T) {
	h := (&Runtime{}).buildRouter()
	for _, spell := range []string{
		"/favicon/..%2Fapp.js",
		"/favicon/%2e%2e/index.html",
		"/..%2Fapp.js",
		"/favicon/../",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, spell, nil))
		if rec.Code != http.StatusFound {
			t.Errorf("%s -> %d, want 302", spell, rec.Code)
			continue
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Errorf("%s -> Location %q, want /login", spell, loc)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/favicon/site.webmanifest", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/favicon/site.webmanifest -> %d, want 200", rec.Code)
	}
}

func TestMutatorsRejectGet(t *testing.T) {
	h := (&Runtime{}).buildRouter()
	tok, _ := sessions.newSession()
	for _, p := range []string{"/api/hid/reset", "/api/handoff/request", "/api/handoff/answer", "/api/session/bye"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s -> %d, want 405", p, rec.Code)
		}
	}
}

func TestLoginHTMLRouteTemplated(t *testing.T) {
	old := version
	version = "9.9.9"
	t.Cleanup(func() { version = old })
	h := (&Runtime{}).buildRouter()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login.html", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/login.html -> %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "9.9.9") || strings.Contains(body, "{{VERSION}}") {
		t.Fatal("/login.html served the raw template")
	}
}
