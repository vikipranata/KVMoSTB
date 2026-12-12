package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSessionAuthStashesToken(t *testing.T) {
	tok, _ := sessions.newSession()
	var got string
	h := sessionAuth(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got = SessionToken(req.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok})
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got != tok {
		t.Fatalf("SessionToken = %q, want %q", got, tok)
	}
}

func TestSessionAuthAnonymousStashesEmpty(t *testing.T) {
	var got string = "sentinel"
	h := sessionAuth(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got = SessionToken(req.Context())
	}))
	// Public path: reachable anonymously, no token stashed.
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got != "" {
		t.Fatalf("SessionToken = %q, want empty for an anonymous request", got)
	}
}
