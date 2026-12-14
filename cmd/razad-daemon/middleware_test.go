package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSecurityHeadersAndHTTPS(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := securityHeaders(enforceHTTPS(next))

	loopback := httptest.NewRequest(http.MethodGet, "http://razad.local/", nil)
	loopback.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, loopback)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("loopback status = %d", rec.Code)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing security headers")
	}

	public := httptest.NewRequest(http.MethodGet, "http://razad.local/api/v1/apps", nil)
	public.RemoteAddr = "203.0.113.5:1234"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, public)
	if rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("public http status = %d, want 426", rec.Code)
	}

	secure := httptest.NewRequest(http.MethodGet, "https://razad.local/", nil)
	secure.RemoteAddr = "203.0.113.5:1234"
	secure.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, secure)
	if rec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("missing HSTS on https")
	}
}
