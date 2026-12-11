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
