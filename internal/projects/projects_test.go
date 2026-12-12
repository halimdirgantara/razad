package projects

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/razad/razad/internal/database"
)

const (
	testUserID = "u-1"
	testOrgID  = "org-1"
)

func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	f := "/tmp/razad-proj-test-" + t.Name() + ".db"
	_ = os.Remove(f)
	db, err := sql.Open("sqlite3", f)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close(); os.Remove(f) })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	mustExec := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	mustExec(`INSERT INTO users (id, name, email, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, datetime('now'), datetime('now'))`,
		testUserID, "User", "u@x.com", "hash")
	mustExec(`INSERT INTO organizations (id, name, slug, owner_user_id, created_at, updated_at) VALUES (?, ?, ?, ?, datetime('now'), datetime('now'))`,
		testOrgID, "Org", "org", testUserID)
	mustExec(`INSERT INTO organization_members (id, organization_id, user_id, role, created_at) VALUES (?, ?, ?, ?, datetime('now'))`,
		"m-1", testOrgID, testUserID, "admin")
	return db
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	return NewService(NewRepository(setupTestDB(t)))
}

func TestCreateAndGet(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	p, err := svc.Create(ctx, testUserID, testOrgID, "My Project", "my-proj")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if p.Name != "My Project" || p.Slug != "my-proj" {
		t.Errorf("unexpected: %+v", p)
	}

	got, err := svc.Get(testUserID, p.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ID != p.ID {
		t.Errorf("id mismatch")
	}
}

func TestCreateInvalidSlug(t *testing.T) {
	svc := newTestService(t)
	for _, slug := range []string{"", "a", "has space", "-leading", "trailing-"} {
		if _, err := svc.Create(context.Background(), testUserID, testOrgID, "x", slug); err != ErrInvalidSlug {
			t.Errorf("slug %q: expected ErrInvalidSlug, got %v", slug, err)
		}
	}
}

func TestCreateInvalidName(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.Create(context.Background(), testUserID, testOrgID, "  ", "valid-slug"); err != ErrInvalidName {
		t.Errorf("expected ErrInvalidName, got %v", err)
	}
}

func TestCreateDuplicateSlug(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if _, err := svc.Create(ctx, testUserID, testOrgID, "First", "dup"); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := svc.Create(ctx, testUserID, testOrgID, "Second", "dup"); err != ErrAlreadyExists {
		t.Errorf("expected ErrAlreadyExists, got %v", err)
	}
}

func TestList(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Create(ctx, testUserID, testOrgID, "A", "proj-a")
	_, _ = svc.Create(ctx, testUserID, testOrgID, "B", "proj-b")

	out, err := svc.List(testUserID, testOrgID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(out) != 2 {
		t.Errorf("expected 2, got %d", len(out))
	}
}

func TestListRequiresOrg(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.List(testUserID, ""); err != ErrAccessDenied {
		t.Errorf("expected ErrAccessDenied, got %v", err)
	}
}

func TestUpdate(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	p, _ := svc.Create(ctx, testUserID, testOrgID, "Original", "orig")

	newName := "Renamed"
	newSlug := "renamed"
	upd, err := svc.Update(ctx, testUserID, p.ID, &newName, &newSlug)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if upd.Name != "Renamed" || upd.Slug != "renamed" {
		t.Errorf("update: %+v", upd)
	}
}

func TestUpdatePartial(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	p, _ := svc.Create(ctx, testUserID, testOrgID, "Original", "orig")

	newName := "Just Renamed"
	upd, err := svc.Update(ctx, testUserID, p.ID, &newName, nil)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if upd.Name != "Just Renamed" {
		t.Errorf("name: %s", upd.Name)
	}
	if upd.Slug != "orig" {
		t.Errorf("slug should be unchanged: %s", upd.Slug)
	}
}

func TestUpdateForbidden(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	p, _ := svc.Create(ctx, testUserID, testOrgID, "valid-name", "valid-slug")
	name := "x"
	if _, err := svc.Update(ctx, "other-user", p.ID, &name, nil); err != ErrAccessDenied {
		t.Errorf("expected ErrAccessDenied, got %v", err)
	}
}

func TestDelete(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	p, _ := svc.Create(ctx, testUserID, testOrgID, "valid-name", "valid-slug")
	if err := svc.Delete(ctx, testUserID, p.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := svc.Get(testUserID, p.ID); err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestValidateNameAndSlug(t *testing.T) {
	if ValidateName("ok") != nil {
		t.Error("ok should validate")
	}
	if ValidateName("   ") != ErrInvalidName {
		t.Error("empty should fail")
	}
	if ValidateSlug("ok-slug") != nil {
		t.Error("ok-slug should validate")
	}
	if ValidateSlug("invalid slug") != ErrInvalidSlug {
		t.Error("spaces should fail")
	}
}

func seedApp(t *testing.T, svc *Service, projectID, name string) {
	t.Helper()
	_, err := svc.repo.db.Exec(
		`INSERT INTO apps (id, project_id, name, slug, runtime, status, created_at, updated_at)
		 VALUES (lower(hex(randomblob(8))), ?, ?, ?, 'go', 'created', datetime('now'), datetime('now'))`,
		projectID, name, name,
	)
	if err != nil {
		t.Fatalf("seed app: %v", err)
	}
}

func TestListIncludesAppCount(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	kosong, _ := svc.Create(ctx, testUserID, testOrgID, "Kosong", "kosong")
	terisi, _ := svc.Create(ctx, testUserID, testOrgID, "Terisi", "terisi")
	seedApp(t, svc, terisi.ID, "api")

	out, err := svc.List(testUserID, testOrgID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	counts := map[string]int{}
	for _, p := range out {
		counts[p.ID] = p.AppCount
	}
	if counts[kosong.ID] != 0 {
		t.Errorf("empty project count = %d, want 0", counts[kosong.ID])
	}
	if counts[terisi.ID] != 1 {
		t.Errorf("filled project count = %d, want 1", counts[terisi.ID])
	}

	got, err := svc.Get(testUserID, terisi.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.AppCount != 1 {
		t.Errorf("Get app_count = %d, want 1", got.AppCount)
	}
}

func TestDeleteRefusesProjectWithApps(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	p, _ := svc.Create(ctx, testUserID, testOrgID, "Produksi", "produksi")
	seedApp(t, svc, p.ID, "web")

	if err := svc.Delete(ctx, testUserID, p.ID); err != ErrNotEmpty {
		t.Fatalf("Delete with apps = %v, want ErrNotEmpty", err)
	}
	if _, err := svc.Get(testUserID, p.ID); err != nil {
		t.Fatalf("project should survive a refused delete: %v", err)
	}
}

func TestUpdateDuplicateSlug(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	_, _ = svc.Create(ctx, testUserID, testOrgID, "Satu", "satu")
	dua, _ := svc.Create(ctx, testUserID, testOrgID, "Dua", "dua")

	slug := "satu"
	if _, err := svc.Update(ctx, testUserID, dua.ID, nil, &slug); err != ErrAlreadyExists {
		t.Fatalf("duplicate slug = %v, want ErrAlreadyExists", err)
	}
}

func TestUpdateNormalizesSlug(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	p, _ := svc.Create(ctx, testUserID, testOrgID, "Awal", "awal")

	slug := "  Baru-Slug  "
	upd, err := svc.Update(ctx, testUserID, p.ID, nil, &slug)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if upd.Slug != "baru-slug" {
		t.Errorf("slug = %q, want baru-slug", upd.Slug)
	}
}

func TestEnsureWorkspaceForNewUser(t *testing.T) {
	svc := newTestService(t)
	const userID = "u-baru"
	if _, err := svc.repo.db.Exec(
		`INSERT INTO users (id, name, email, password_hash, created_at, updated_at)
		 VALUES (?, ?, ?, 'hash', datetime('now'), datetime('now'))`,
		userID, "Baru", "baru@x.com",
	); err != nil {
		t.Fatalf("seed user: %v", err)
	}

	orgID, err := svc.EnsureWorkspace(userID)
	if err != nil {
		t.Fatalf("EnsureWorkspace: %v", err)
	}
	if orgID != "org-"+userID {
		t.Errorf("org = %q, want org-"+userID, orgID)
	}

	out, err := svc.List(userID, orgID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(out) != 1 || out[0].Name != "Default Project" {
		t.Fatalf("workspace projects = %+v, want one Default Project", out)
	}

	lagi, err := svc.EnsureWorkspace(userID)
	if err != nil || lagi != orgID {
		t.Fatalf("EnsureWorkspace not idempotent: %q %v", lagi, err)
	}
	out2, _ := svc.List(userID, orgID)
	if len(out2) != 1 {
		t.Errorf("second call duplicated the project: %d", len(out2))
	}
}
