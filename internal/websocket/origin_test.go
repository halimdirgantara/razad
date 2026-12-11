package websocket

import (
	"net/http/httptest"
	"testing"
)

func TestAsalDiizinkan(t *testing.T) {
	kasus := []struct {
		nama    string
		origin  string
		host    string
		izinkan []string
		harusOK bool
	}{
		{"tanpa origin (klien non-browser)", "", "razad.local:8080", nil, true},
		{"host sama", "http://razad.local:8080", "razad.local:8080", nil, true},
		{"host sama beda huruf besar", "http://RAZAD.local:8080", "razad.local:8080", nil, true},
		{"origin lain ditolak", "http://jahat.test", "razad.local:8080", nil, false},
		{"origin lain diizinkan eksplisit", "http://localhost:5173", "razad.local:8080", []string{"http://localhost:5173"}, true},
		{"izin dengan garis miring akhir", "http://localhost:5173", "razad.local:8080", []string{"http://localhost:5173/"}, true},
		{"skema berbeda ditolak", "https://razad.local:8080", "razad.local:8080", nil, false},
		{"origin rusak ditolak", "bukan url", "razad.local:8080", nil, false},
		{"https di belakang proxy", "https://razad.local", "razad.local", nil, true},
	}

	for _, k := range kasus {
		t.Run(k.nama, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://"+k.host+"/ws", nil)
			r.Host = k.host
			if k.nama == "https di belakang proxy" {
				r.Header.Set("X-Forwarded-Proto", "https")
			}
			if k.origin != "" {
				r.Header.Set("Origin", k.origin)
			}
			if dapat := asalDiizinkan(r, k.izinkan); dapat != k.harusOK {
				t.Errorf("origin=%q host=%q izin=%v: dapat %v, mau %v", k.origin, k.host, k.izinkan, dapat, k.harusOK)
			}
		})
	}
}
