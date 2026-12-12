package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/razad/razad/internal/app"
	"github.com/razad/razad/internal/audit"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/database"
	"github.com/razad/razad/internal/job"
	"github.com/razad/razad/internal/org"
	"github.com/razad/razad/internal/projects"
	"github.com/razad/razad/internal/requestctx"
)

type perlengkapan struct {
	handler  *Handler
	userID   string
	userLain string
}

func siapkan(t *testing.T) *perlengkapan {
	t.Helper()

	db, err := sql.Open("sqlite3", t.TempDir()+"/razad-events.db")
	if err != nil {
		t.Fatalf("buka db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrasi: %v", err)
	}

	authRepo := auth.NewRepository(db)
	orgRepo := org.NewRepository(db)
	projectRepo := projects.NewRepository(db)
	_, _ = db.Exec(`UPDATE users SET is_operator = 1`)
	appRepo := app.NewRepository(db)
	auditSvc := audit.NewService(db)
	jobSvc := job.NewService(job.NewRepository(db))

	u1, err := authRepo.CreateUser("Satu", "satu@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	u2, err := authRepo.CreateUser("Dua", "dua@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}

	organisasi, err := orgRepo.Create("Rumah", "rumah", u1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orgRepo.AddMember(organisasi.ID, u1.ID, "owner"); err != nil {
		t.Fatal(err)
	}
	proyek, err := projectRepo.Create(organisasi.ID, "Proyek", "proyek")
	if err != nil {
		t.Fatal(err)
	}
	aplikasi, err := appRepo.CreateForUser(u1.ID, "", proyek.ID, "Toko Uji", "", "node", "")
	if err != nil {
		t.Fatal(err)
	}
	dep, err := appRepo.CreateDeployment(aplikasi.ID, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := appRepo.UpdateDeploymentStatus(dep.ID, "failed", "start verification: process not running"); err != nil {
		t.Fatal(err)
	}

	if err := jobSvc.Register("log_retention", func(ctx context.Context) (string, error) {
		return "tidak ada berkas lama", nil
	}); err != nil {
		t.Fatal(err)
	}
	j, err := jobSvc.Create("Retensi log", "log_retention", 3600)
	if err != nil {
		t.Fatal(err)
	}
	run, err := jobSvc.RunNow(context.Background(), j.ID)
	if err != nil {
		t.Fatalf("run now: %v", err)
	}
	_ = run

	if err := auditSvc.Record(context.Background(), u1.ID, "app.create", "app", aplikasi.ID, nil); err != nil {
		t.Fatal(err)
	}

	return &perlengkapan{
		handler:  NewHandler(auditSvc, appRepo, jobSvc),
		userID:   u1.ID,
		userLain: u2.ID,
	}
}

func (p *perlengkapan) minta(userID, query string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/events"+query, nil)
	ctx := requestctx.WithUserID(context.Background(), userID)
	ctx = context.WithValue(ctx, auth.ContextUserKey, &auth.UserInfo{ID: userID, IsOperator: true})
	return r.WithContext(ctx)
}

func baca(t *testing.T, rec *httptest.ResponseRecorder) []Event {
	t.Helper()
	var body struct {
		Events []Event `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("badan bukan JSON: %v (%s)", err, rec.Body.String())
	}
	return body.Events
}

func TestGabunganTigaSumber(t *testing.T) {
	p := siapkan(t)

	rec := httptest.NewRecorder()
	p.handler.List(rec, p.minta(p.userID, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}

	daftar := baca(t, rec)
	if len(daftar) != 3 {
		t.Fatalf("mau 3 event (audit, deployment, job), dapat %d: %#v", len(daftar), daftar)
	}

	jenis := map[string]Event{}
	for _, e := range daftar {
		jenis[e.Kind] = e
	}
	if e, ok := jenis["deployment"]; !ok || e.Severity != "error" || e.RefID == "" {
		t.Errorf("event deployment salah: %#v", jenis["deployment"])
	}
	if e := jenis["job"]; e.Severity != "info" {
		t.Errorf("job sukses harus info: %#v", e)
	}
	if e := jenis["audit"]; e.Title != "app.create" {
		t.Errorf("judul audit salah: %#v", e)
	}

	// Urutan menurun berdasarkan waktu.
	for i := 1; i < len(daftar); i++ {
		if daftar[i-1].OccurredAt.Before(daftar[i].OccurredAt) {
			t.Errorf("urutan tidak menurun di indeks %d", i)
		}
	}
}

func TestFilterJenisDanTingkat(t *testing.T) {
	p := siapkan(t)

	rec := httptest.NewRecorder()
	p.handler.List(rec, p.minta(p.userID, "?kind=audit"))
	if got := baca(t, rec); len(got) != 1 || got[0].Kind != "audit" {
		t.Errorf("filter kind=audit salah: %#v", got)
	}

	rec = httptest.NewRecorder()
	p.handler.List(rec, p.minta(p.userID, "?severity=error"))
	got := baca(t, rec)
	if len(got) != 1 || got[0].Kind != "deployment" {
		t.Errorf("filter severity=error salah: %#v", got)
	}

	rec = httptest.NewRecorder()
	p.handler.List(rec, p.minta(p.userID, "?limit=1"))
	if got := baca(t, rec); len(got) != 1 {
		t.Errorf("limit=1 harus satu baris, dapat %d", len(got))
	}
}

func TestPenggunaLainTidakMelihatMilikOrang(t *testing.T) {
	p := siapkan(t)

	rec := httptest.NewRecorder()
	p.handler.List(rec, p.minta(p.userLain, ""))
	got := baca(t, rec)
	for _, e := range got {
		if e.Kind == "audit" || e.Kind == "deployment" {
			t.Errorf("pengguna lain tidak boleh melihat %s: %#v", e.Kind, e)
		}
	}
}
