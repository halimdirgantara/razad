package policies

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/razad/razad/internal/database"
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
	h := NewHandler(nil, Info{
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
	h := NewHandler(nil, Info{})
	rec := httptest.NewRecorder()
	h.List(rec, minta(""))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("tanpa pengguna harus 401, dapat %d", rec.Code)
	}
}

func TestItemMenyimpanDanMengembalikan(t *testing.T) {
	db, err := sql.Open("sqlite3", t.TempDir()+"/razad-policies-http.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, name, email, password_hash) VALUES ('u1','Satu','satu@example.com','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO organizations (id, name, slug, owner_user_id) VALUES ('o1','Rumah','rumah','u1')`); err != nil {
		t.Fatal(err)
	}

	svc := NewService(NewRepository(db))
	h := NewHandler(svc, Info{})

	// Tanpa organisasi aktif, perubahan ditolak.
	r := httptest.NewRequest(http.MethodPut, "/api/v1/policies/deploy_disabled", strings.NewReader(`{"value":"true"}`))
	r = r.WithContext(requestctx.WithUserID(context.Background(), "u1"))
	rec := httptest.NewRecorder()
	h.Item(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("tanpa org harus 400, dapat %d", rec.Code)
	}

	// Dengan organisasi: simpan, baca, lalu reset.
	ctx := requestctx.WithUserID(context.Background(), "u1")
	ctx = requestctx.WithOrgID(ctx, "o1")
	r = httptest.NewRequest(http.MethodPut, "/api/v1/policies/deploy_disabled", strings.NewReader(`{"value":"true"}`))
	rec = httptest.NewRecorder()
	h.Item(rec, r.WithContext(ctx))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("simpan: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.List(rec, httptest.NewRequest(http.MethodGet, "/api/v1/policies", nil).WithContext(ctx))
	var body struct {
		Policies []Policy `json:"policies"`
		Editable bool     `json:"editable"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if !body.Editable {
		t.Error("dengan organisasi, editable harus true")
	}
	var ketemu bool
	for _, p := range body.Policies {
		if p.ID == "deploy_disabled" && p.Editable && p.Value == "true" && p.Overridden {
			ketemu = true
		}
	}
	if !ketemu {
		t.Errorf("override tidak muncul: %#v", body.Policies)
	}

	r = httptest.NewRequest(http.MethodDelete, "/api/v1/policies/deploy_disabled", nil)
	rec = httptest.NewRecorder()
	h.Item(rec, r.WithContext(ctx))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("reset: %d", rec.Code)
	}
	if v, _ := svc.Overrides("o1"); len(v) != 0 {
		t.Errorf("setelah reset harus kosong: %#v", v)
	}
}
