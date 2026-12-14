package domains

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/razad/razad/internal/database"
)

const testUserID = "user-dom-1"
const testOrgID = "org-dom-1"

func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	dsn := "file:" + filepath.Join(dir, "dom.db") + "?_busy_timeout=5000"
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	db := setupTestDB(t)
	return NewService(NewRepository(db))
}

func TestValidateName(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{"valid", "example.com", false},
		{"valid subdomain", "api.example.com", false},
		{"valid hyphen", "my-app.example.com", false},
		{"empty", "", true},
		{"single label", "localhost", true},
		{"underscore", "bad_name.com", true},
		{"uppercase", "Example.com", true},
		{"trailing dash", "bad-.com", true},
		{"space", "bad name.com", true},
		{"path", "example.com/path", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateName(c.input)
			if (err != nil) != c.wantErr {
				t.Errorf("ValidateName(%q) err=%v, wantErr=%v", c.input, err, c.wantErr)
			}
		})
	}
}

func TestCreateAndGet(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	d, err := svc.Create(ctx, testUserID, testOrgID, "example.com", 8080, false)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if d.Name != "example.com" {
		t.Errorf("name: got %s, want example.com", d.Name)
	}
	if d.Status != "pending" {
		t.Errorf("status: got %s, want pending", d.Status)
	}

	got, err := svc.Get(testUserID, testOrgID, d.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "example.com" {
		t.Errorf("Get name: %s", got.Name)
	}
}

func TestCreateDuplicateName(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	if _, err := svc.Create(ctx, testUserID, testOrgID, "dup.com", 80, false); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err := svc.Create(ctx, testUserID, testOrgID, "dup.com", 80, false)
	if err != ErrAlreadyExists {
		t.Errorf("expected ErrAlreadyExists, got %v", err)
	}
}

func TestCreateInvalidName(t *testing.T) {
	svc := newTestService(t)
	_, err := svc.Create(context.Background(), testUserID, testOrgID, "not a domain", 80, false)
	if err != ErrInvalidName {
		t.Errorf("expected ErrInvalidName, got %v", err)
	}
}

func TestListForOrg(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	_, _ = svc.Create(ctx, testUserID, testOrgID, "a.com", 80, false)
	_, _ = svc.Create(ctx, testUserID, testOrgID, "b.com", 80, false)

	domains, err := svc.List(testUserID, testOrgID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(domains) != 2 {
		t.Errorf("expected 2, got %d", len(domains))
	}
}

func TestUpdate(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	d, _ := svc.Create(ctx, testUserID, testOrgID, "ex.com", 80, false)

	tls := true
	port := 443
	upd, err := svc.Update(ctx, testUserID, testOrgID, d.ID, &port, &tls)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if upd.TargetPort != 443 {
		t.Errorf("port: %d", upd.TargetPort)
	}
	if !upd.TLSEnabled {
		t.Error("tls should be enabled")
	}
}

func TestBindAndUnbind(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	d, _ := svc.Create(ctx, testUserID, testOrgID, "ex.com", 80, false)

	b, err := svc.Bind(ctx, testUserID, testOrgID, d.ID, "app-1", 3000, "/")
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if b.Port != 3000 {
		t.Errorf("port: %d", b.Port)
	}

	dwb, err := svc.GetWithBindings(testUserID, testOrgID, d.ID)
	if err != nil {
		t.Fatalf("GetWithBindings: %v", err)
	}
	if len(dwb.Bindings) != 1 {
		t.Errorf("bindings: %d", len(dwb.Bindings))
	}

	if err := svc.Unbind(ctx, testUserID, testOrgID, d.ID, "app-1"); err != nil {
		t.Fatalf("Unbind: %v", err)
	}

	dwb, _ = svc.GetWithBindings(testUserID, testOrgID, d.ID)
	if len(dwb.Bindings) != 0 {
		t.Errorf("bindings after unbind: %d", len(dwb.Bindings))
	}
}

func TestBindInvalidPort(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	d, _ := svc.Create(ctx, testUserID, testOrgID, "ex.com", 80, false)

	if _, err := svc.Bind(ctx, testUserID, testOrgID, d.ID, "app-1", 0, "/"); err == nil {
		t.Error("expected error for invalid port")
	}
	if _, err := svc.Bind(ctx, testUserID, testOrgID, d.ID, "app-1", 70000, "/"); err == nil {
		t.Error("expected error for out-of-range port")
	}
}

func TestDelete(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	d, _ := svc.Create(ctx, testUserID, testOrgID, "ex.com", 80, false)
	if err := svc.Delete(ctx, testUserID, testOrgID, d.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := svc.Get(testUserID, testOrgID, d.ID); err != ErrNotFound {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestMarkActive(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	d, _ := svc.Create(ctx, testUserID, testOrgID, "ex.com", 80, false)
	if err := svc.MarkActive(d.ID); err != nil {
		t.Fatalf("MarkActive: %v", err)
	}
	got, _ := svc.Get(testUserID, testOrgID, d.ID)
	if got.Status != "active" {
		t.Errorf("status: %s", got.Status)
	}
}

func TestDomainNameRejectsLongLabel(t *testing.T) {
	// 64-char label is invalid per DNS (max 63 chars).
	longLabel := strings.Repeat("a", 64)
	if err := ValidateName(longLabel + ".com"); err != ErrInvalidName {
		t.Errorf("expected ErrInvalidName for long label, got %v", err)
	}
}

func TestVerifyDomainTXT(t *testing.T) {
	svc := newTestService(t)
	d, err := svc.Create(context.Background(), testUserID, testOrgID, "verify.example.com", 3000, false)
	if err != nil {
		t.Fatal(err)
	}
	if d.VerificationToken == "" {
		t.Fatal("missing verification token")
	}
	svc.SetTXTLookup(func(name string) ([]string, error) {
		if name != "_razad."+d.Name {
			t.Fatalf("lookup = %q", name)
		}
		return []string{"wrong", d.VerificationToken}, nil
	})
	got, err := svc.Verify(context.Background(), testUserID, testOrgID, d.ID)
	if err != nil || got.Status != "active" {
		t.Fatalf("verify = %+v %v", got, err)
	}
	ok, err := svc.DomainVerified(testOrgID, d.Name)
	if err != nil || !ok {
		t.Fatalf("DomainVerified = %v %v", ok, err)
	}
}
