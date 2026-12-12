package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/database"
	"github.com/razad/razad/internal/org"
	"github.com/razad/razad/internal/requestctx"
)

type perlengkapan struct {
	handler *Handler
	auth    *auth.Service
	orgs    *org.Repository
	userID  string
	token   string
	orgID   string
}

func siapkan(t *testing.T) *perlengkapan {
	t.Helper()

	berkas := t.TempDir() + "/razad-settings.db"
	db, err := sql.Open("sqlite3", berkas)
	if err != nil {
		t.Fatalf("buka db: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		os.Remove(berkas)
	})
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrasi: %v", err)
	}

	authRepo := auth.NewRepository(db)
	authSvc := auth.NewService(authRepo, 60)
	orgRepo := org.NewRepository(db)

	if _, err := authSvc.Register("Halim", "pengguna@example.com", "password123"); err != nil {
		t.Fatalf("register: %v", err)
	}
	login, err := authSvc.Login("pengguna@example.com", "password123", auth.ClientInfo{IP: "127.0.0.1", UserAgent: "uji"})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	orgRow, err := orgRepo.Create("Rumah", "rumah", login.User.ID)
	if err != nil {
		t.Fatalf("buat org: %v", err)
	}
	if _, err := orgRepo.AddMember(orgRow.ID, login.User.ID, "owner"); err != nil {
		t.Fatalf("tambah anggota: %v", err)
	}

	h := NewHandler(authSvc, orgRepo, Info{
		Version: "uji", Mode: "self-hosted", Port: 8099,
		DataDir: "/var/lib/razad", DBPath: "/var/lib/razad/razad.db",
		Runner: "local", SessionTTLMinutes: 60,
		DiskWarnPercent: 80, DiskCritPercent: 90,
	})
	return &perlengkapan{handler: h, auth: authSvc, orgs: orgRepo, userID: login.User.ID, token: login.Token, orgID: orgRow.ID}
}

func (p *perlengkapan) permintaan(method, target, body string) *http.Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, target, nil)
	} else {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	ctx := requestctx.WithUserID(context.Background(), p.userID)
	ctx = requestctx.WithToken(ctx, p.token)
	return r.WithContext(ctx)
}

type amplopGalat struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func bacaGalat(t *testing.T, rec *httptest.ResponseRecorder) amplopGalat {
	t.Helper()
	var e amplopGalat
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("badan bukan JSON: %v (%s)", err, rec.Body.String())
	}
	return e
}

func TestProfilMenampilkanOrganisasi(t *testing.T) {
	p := siapkan(t)

	rec := httptest.NewRecorder()
	p.handler.Profile(rec, p.permintaan(http.MethodGet, "/api/v1/settings/profile", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		User auth.UserInfo    `json:"user"`
		Orgs []org.Membership `json:"organizations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.User.Email != "pengguna@example.com" {
		t.Errorf("email salah: %#v", body.User)
	}
	if len(body.Orgs) != 1 || body.Orgs[0].Role != "owner" || body.Orgs[0].Slug != "rumah" {
		t.Errorf("organisasi salah: %#v", body.Orgs)
	}
}

func TestUbahNamaMenolakKosong(t *testing.T) {
	p := siapkan(t)

	rec := httptest.NewRecorder()
	p.handler.Profile(rec, p.permintaan(http.MethodPatch, "/api/v1/settings/profile", `{"name":"   "}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("nama kosong harus 400, dapat %d", rec.Code)
	}
	if e := bacaGalat(t, rec); e.Error.Code != "invalid_name" {
		t.Errorf("kode salah: %#v", e)
	}

	rec = httptest.NewRecorder()
	p.handler.Profile(rec, p.permintaan(http.MethodPatch, "/api/v1/settings/profile", `{"name":"Halim D"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("ubah nama: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		User auth.UserInfo `json:"user"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body.User.Name != "Halim D" {
		t.Errorf("nama tidak tersimpan: %#v", body.User)
	}
}

func TestGantiKataSandiMencabutSesiLain(t *testing.T) {
	p := siapkan(t)
	kedua, err := p.auth.Login("pengguna@example.com", "password123", auth.ClientInfo{IP: "10.0.0.2"})
	if err != nil {
		t.Fatalf("login kedua: %v", err)
	}

	rec := httptest.NewRecorder()
	p.handler.Password(rec, p.permintaan(http.MethodPost, "/api/v1/settings/password", `{"current_password":"salah","new_password":"passwordbaru"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("kata sandi lama salah harus 400, dapat %d", rec.Code)
	}
	if e := bacaGalat(t, rec); e.Error.Code != "wrong_password" {
		t.Errorf("kode salah: %#v", e)
	}

	rec = httptest.NewRecorder()
	p.handler.Password(rec, p.permintaan(http.MethodPost, "/api/v1/settings/password", `{"current_password":"password123","new_password":"pendek"}`))
	if e := bacaGalat(t, rec); rec.Code != http.StatusBadRequest || e.Error.Code != "weak_password" {
		t.Errorf("kata sandi pendek: %d %#v", rec.Code, e)
	}

	rec = httptest.NewRecorder()
	p.handler.Password(rec, p.permintaan(http.MethodPost, "/api/v1/settings/password", `{"current_password":"password123","new_password":"passwordbaru"}`))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ganti kata sandi: %d %s", rec.Code, rec.Body.String())
	}

	if _, err := p.auth.ValidateSession(p.token); err != nil {
		t.Errorf("sesi yang mengganti harus hidup: %v", err)
	}
	if _, err := p.auth.ValidateSession(kedua.Token); err != auth.ErrSessionNotFound {
		t.Errorf("sesi lain harus dicabut: %v", err)
	}
}

func TestSesiDaftarDanCabut(t *testing.T) {
	p := siapkan(t)
	if _, err := p.auth.Login("pengguna@example.com", "password123", auth.ClientInfo{IP: "10.0.0.2", UserAgent: "Ponsel"}); err != nil {
		t.Fatalf("login kedua: %v", err)
	}

	rec := httptest.NewRecorder()
	p.handler.Sessions(rec, p.permintaan(http.MethodGet, "/api/v1/settings/sessions", ""))
	var body struct {
		Sessions []auth.SessionInfo `json:"sessions"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if len(body.Sessions) != 2 {
		t.Fatalf("mau 2 sesi, dapat %d", len(body.Sessions))
	}

	var idSendiri, idLain string
	for _, s := range body.Sessions {
		if s.Current {
			idSendiri = s.ID
		} else {
			idLain = s.ID
		}
	}

	rec = httptest.NewRecorder()
	p.handler.Session(rec, p.permintaan(http.MethodDelete, "/api/v1/settings/sessions/"+idSendiri, ""))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("mencabut sesi sendiri harus 400, dapat %d", rec.Code)
	}
	if e := bacaGalat(t, rec); e.Error.Code != "current_session" {
		t.Errorf("kode salah: %#v", e)
	}

	rec = httptest.NewRecorder()
	p.handler.Session(rec, p.permintaan(http.MethodDelete, "/api/v1/settings/sessions/"+idLain, ""))
	if rec.Code != http.StatusNoContent {
		t.Errorf("mencabut sesi lain: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	p.handler.Session(rec, p.permintaan(http.MethodDelete, "/api/v1/settings/sessions/tidak-ada", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("sesi asing harus 404, dapat %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	p.handler.Sessions(rec, p.permintaan(http.MethodDelete, "/api/v1/settings/sessions", ""))
	var hasil struct {
		Revoked int64 `json:"revoked"`
	}
	json.Unmarshal(rec.Body.Bytes(), &hasil)
	if rec.Code != http.StatusOK || hasil.Revoked != 0 {
		t.Errorf("tidak ada sesi lain: %d %#v", rec.Code, hasil)
	}
}

func TestSystemInfo(t *testing.T) {
	p := siapkan(t)

	rec := httptest.NewRecorder()
	p.handler.System(rec, p.permintaan(http.MethodGet, "/api/v1/system/info", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["version"] != "uji" || body["process_runner"] != "local" {
		t.Errorf("isi salah: %#v", body)
	}
	if body["uptime_seconds"] != float64(0) {
		t.Errorf("StartedAt kosong harus uptime 0, dapat %#v", body["uptime_seconds"])
	}
}
