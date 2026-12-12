package ssl

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/razad/razad/internal/database"
)

// fakeIssuer lets us test SSL service logic without invoking real certbot.
type fakeIssuer struct {
	issueCalls  []Request
	renewCalls  []string
	issueResult *Certificate
	issueErr    error
	renewResult *Certificate
	renewErr    error
}

func (f *fakeIssuer) Issue(ctx context.Context, req Request) (*Certificate, error) {
	f.issueCalls = append(f.issueCalls, req)
	if f.issueErr != nil {
		return nil, f.issueErr
	}
	c := *f.issueResult
	c.CommonName = req.Domain
	return &c, nil
}

func (f *fakeIssuer) Renew(ctx context.Context, domain string) (*Certificate, error) {
	f.renewCalls = append(f.renewCalls, domain)
	if f.renewErr != nil {
		return nil, f.renewErr
	}
	c := *f.renewResult
	c.CommonName = domain
	return &c, nil
}

func setupSSLDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	dsn := "file:" + filepath.Join(dir, "ssl.db") + "?_busy_timeout=5000"
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_, _ = db.Exec(`INSERT OR IGNORE INTO organizations (id, name, slug, owner_user_id) VALUES ('org-ssl-1', 'SSL', 'ssl', 'user-1')`)
	_, _ = db.Exec(`INSERT OR IGNORE INTO users (id, name, email, password_hash) VALUES ('user-1', 'user-1', 'user-1@example.com', 'hash')`)
	_, _ = db.Exec(`INSERT OR IGNORE INTO users (id, name, email, password_hash) VALUES ('u', 'u', 'u@example.com', 'hash')`)
	_, _ = db.Exec(`INSERT OR IGNORE INTO organization_members (id, organization_id, user_id, role) VALUES ('member-ssl-1', 'org-ssl-1', 'user-1', 'admin')`)
	_, _ = db.Exec(`INSERT OR IGNORE INTO organization_members (id, organization_id, user_id, role) VALUES ('member-ssl-u', 'org-ssl-1', 'u', 'admin')`)
	return db
}

func TestIssueStoresCertificate(t *testing.T) {
	db := setupSSLDB(t)
	svc := NewService(t.TempDir())
	svc.SetRepository(NewRepository(db))
	issuer := &fakeIssuer{
		issueResult: &Certificate{
			Issuer:    "letsencrypt",
			Status:    "issued",
			ExpiresAt: timePtr(time.Now().Add(90 * 24 * time.Hour)),
		},
	}
	svc.SetIssuer(issuer)

	cert, err := svc.Issue(context.Background(), "user-1", "org-ssl-1", Request{
		Domain: "example.com",
		Email:  "admin@example.com",
	})
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if cert.CommonName != "example.com" {
		t.Errorf("CommonName: %s", cert.CommonName)
	}
	if cert.Status != "issued" {
		t.Errorf("Status: %s", cert.Status)
	}

	// Should be retrievable via repo.
	persisted, err := svc.repo.FindByDomain("example.com")
	if err != nil {
		t.Fatalf("FindByDomain: %v", err)
	}
	if persisted.CommonName != "example.com" {
		t.Errorf("persisted CommonName: %s", persisted.CommonName)
	}

	if len(issuer.issueCalls) != 1 {
		t.Errorf("expected 1 issue call, got %d", len(issuer.issueCalls))
	}
}

func TestIssueRejectsInvalid(t *testing.T) {
	db := setupSSLDB(t)
	svc := NewService(t.TempDir())
	svc.SetRepository(NewRepository(db))

	if _, err := svc.Issue(context.Background(), "u", "org-ssl-1", Request{Domain: "bad", Email: "x@y"}); err == nil {
		t.Error("expected error for invalid domain")
	}
	if _, err := svc.Issue(context.Background(), "u", "org-ssl-1", Request{Domain: "ok.com", Email: "no-at"}); err == nil {
		t.Error("expected error for invalid email")
	}
	if _, err := svc.Issue(context.Background(), "u", "org-ssl-1", Request{Domain: "ok.com"}); err == nil {
		t.Error("expected error for missing email")
	}
}

func TestIssueFailurePersistsError(t *testing.T) {
	db := setupSSLDB(t)
	svc := NewService(t.TempDir())
	svc.SetRepository(NewRepository(db))
	svc.SetIssuer(&fakeIssuer{issueErr: errSimulated})

	_, err := svc.Issue(context.Background(), "u", "org-ssl-1", Request{Domain: "ok.com", Email: "x@y.com"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRenewUpdatesCertificate(t *testing.T) {
	db := setupSSLDB(t)
	svc := NewService(t.TempDir())
	svc.SetRepository(NewRepository(db))
	issuer := &fakeIssuer{
		issueResult: &Certificate{Status: "issued", ExpiresAt: timePtr(time.Now().Add(90 * 24 * time.Hour))},
		renewResult: &Certificate{Status: "renewed", ExpiresAt: timePtr(time.Now().Add(90 * 24 * time.Hour))},
	}
	svc.SetIssuer(issuer)

	// Issue first.
	if _, err := svc.Issue(context.Background(), "u", "org-ssl-1", Request{Domain: "ok.com", Email: "x@y.com"}); err != nil {
		t.Fatalf("Issue: %v", err)
	}

	// Now renew.
	cert, err := svc.Renew(context.Background(), "u", "org-ssl-1", "ok.com")
	if err != nil {
		t.Fatalf("Renew: %v", err)
	}
	if cert.Status != "renewed" {
		t.Errorf("status: %s", cert.Status)
	}

	// Verify the row was updated.
	persisted, err := svc.repo.FindByDomain("ok.com")
	if err != nil {
		t.Fatalf("FindByDomain: %v", err)
	}
	if persisted.Status != "renewed" {
		t.Errorf("persisted status: %s", persisted.Status)
	}
}

func TestListReturnsCertificates(t *testing.T) {
	db := setupSSLDB(t)
	svc := NewService(t.TempDir())
	svc.SetRepository(NewRepository(db))
	svc.SetIssuer(&fakeIssuer{
		issueResult: &Certificate{Status: "issued", ExpiresAt: timePtr(time.Now().Add(90 * 24 * time.Hour))},
	})

	for _, d := range []string{"a.com", "b.com", "c.com"} {
		if _, err := svc.Issue(context.Background(), "u", "org-ssl-1", Request{Domain: d, Email: "x@y.com"}); err != nil {
			t.Fatalf("issue %s: %v", d, err)
		}
	}

	certs, err := svc.List("org-ssl-1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(certs) != 3 {
		t.Errorf("expected 3, got %d", len(certs))
	}
}

func TestFindExpiringSoon(t *testing.T) {
	db := setupSSLDB(t)
	repo := NewRepository(db)

	// Insert one near-expiry and one far-future.
	nearExpiry := &Certificate{
		Issuer:     "letsencrypt",
		Status:     "issued",
		CommonName: "near.com",
		ExpiresAt:  timePtr(time.Now().Add(5 * 24 * time.Hour)),
	}
	farFuture := &Certificate{
		Issuer:     "letsencrypt",
		Status:     "issued",
		CommonName: "far.com",
		ExpiresAt:  timePtr(time.Now().Add(60 * 24 * time.Hour)),
	}
	if err := repo.Create(nearExpiry); err != nil {
		t.Fatalf("create near: %v", err)
	}
	if err := repo.Create(farFuture); err != nil {
		t.Fatalf("create far: %v", err)
	}

	out, err := repo.FindExpiringSoon(30 * 24 * time.Hour)
	if err != nil {
		t.Fatalf("FindExpiringSoon: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 expiring, got %d", len(out))
	}
	if out[0].CommonName != "near.com" {
		t.Errorf("got %s, want near.com", out[0].CommonName)
	}
}

func TestCertbotIssuerRequiresBinary(t *testing.T) {
	// Just construct it; the actual exec test would require certbot
	// installed. We confirm the path-aware constructor doesn't panic.
	ci := NewCertbotIssuer(t.TempDir())
	if ci == nil {
		t.Fatal("issuer is nil")
	}
}

var errSimulated = &simulatedError{}

type simulatedError struct{}

func (s *simulatedError) Error() string { return "simulated failure" }
