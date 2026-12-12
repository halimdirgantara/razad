package policies

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/razad/razad/internal/requestctx"
)

func minta(userID string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/policies", nil)
	if userID == "" {
		return r
	}
	return r.WithContext(requestctx.WithUserID(context.Background(), userID))
}

func TestDaftarKebijakanMencerminkanKonfigurasi(t *testing.T) {
	h := NewHandler(Info{
		DiskWarnPercent:   80,
		DiskCritPercent:   90,
		SessionTTLMinutes: 1440,
		AllowedOrigins:    []string{"http://localhost:5173"},
		AutoMigrate:       true,
		Runner:            "local",
	})

	rec := httptest.NewRecorder()
	h.List(rec, minta("pengguna"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Policies []Policy `json:"policies"`
		Editable bool     `json:"editable"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Editable {
		t.Error("halaman kebijakan belum bisa diedit; editable harus false")
	}
	if len(body.Policies) < 10 {
		t.Fatalf("mau daftar kebijakan lengkap, dapat %d", len(body.Policies))
	}

	cari := func(id string) Policy {
		for _, p := range body.Policies {
			if p.ID == id {
				return p
			}
		}
		t.Fatalf("kebijakan %q tidak ada", id)
		return Policy{}
	}

	if v := cari("login_throttle").Value; !strings.Contains(v, "5 failed attempts") {
		t.Errorf("throttle salah: %q", v)
	}
	if v := cari("disk_capacity").Value; !strings.Contains(v, "80%") || !strings.Contains(v, "90%") {
		t.Errorf("ambang disk salah: %q", v)
	}
	if v := cari("session_ttl").Value; v != "1440 minutes" {
		t.Errorf("TTL sesi salah: %q", v)
	}
	if v := cari("websocket_origin").Value; !strings.Contains(v, "localhost:5173") {
		t.Errorf("origin websocket salah: %q", v)
	}
	if v := cari("auto_migrate").Value; !strings.Contains(v, "on") {
		t.Errorf("auto migrate salah: %q", v)
	}
}

func TestTanpaSesiDitolak(t *testing.T) {
	h := NewHandler(Info{})
	rec := httptest.NewRecorder()
	h.List(rec, minta(""))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("tanpa pengguna harus 401, dapat %d", rec.Code)
	}
}
