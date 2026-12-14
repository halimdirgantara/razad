package auth

import (
	"net/http/httptest"
	"testing"
)

func TestExtractToken(t *testing.T) {
	kasus := []struct {
		nama   string
		path   string
		header string
		proto  string
		mau    string
	}{
		{"header bearer", "/api/v1/apps", "Bearer abc123", "", "abc123"},
		{"subprotocol di /ws", "/ws", "", "bearer.abc123", "abc123"},
		{"query di rute REST ditolak", "/api/v1/apps?token=abc123", "", "", ""},
		{"tanpa token", "/api/v1/apps", "", "", ""},
		{"skema lain ditolak", "/api/v1/apps", "Basic abc123", "", ""},
	}

	for _, k := range kasus {
		t.Run(k.nama, func(t *testing.T) {
			r := httptest.NewRequest("GET", k.path, nil)
			if k.header != "" {
				r.Header.Set("Authorization", k.header)
			}
			if k.proto != "" {
				r.Header.Set("Sec-WebSocket-Protocol", k.proto)
			}
			if dapat := extractToken(r); dapat != k.mau {
				t.Errorf("dapat %q, mau %q", dapat, k.mau)
			}
		})
	}
}
