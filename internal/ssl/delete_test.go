package ssl

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/razad/razad/internal/requestctx"
)

const (
	delOrgID   = "org-delete-1"
	delAdminID = "user-del-admin"
	delMember  = "user-del-member"
)

func seedDeleteOrg(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, u := range []struct{ id, role string }{{delAdminID, "admin"}, {delMember, "member"}} {
		if _, err := db.Exec(
			`INSERT INTO users (id, name, email, password_hash) VALUES (?, ?, ?, 'hash')`,
			u.id, u.id, u.id+"@example.com",
		); err != nil {
			t.Fatalf("seed user: %v", err)
		}
		if _, err := db.Exec(
			`INSERT INTO organization_members (id, organization_id, user_id, role)
			 VALUES (?, ?, ?, ?)`,
			"member-"+u.id, delOrgID, u.id, u.role,
		); err != nil {
			t.Fatalf("seed membership: %v", err)
		}
	}
	if _, err := db.Exec(
		`INSERT INTO organizations (id, name, slug, owner_user_id) VALUES (?, 'Del Org', 'del-org', ?)`,
		delOrgID, delAdminID,
	); err != nil {
		t.Fatalf("seed org: %v", err)
	}
}

func newDeleteTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db := setupSSLDB(t)
	seedDeleteOrg(t, db)
	svc := NewService(t.TempDir())
	svc.SetRepository(NewRepository(db))
	return svc, db
}

func insertCert(t *testing.T, db *sql.DB, id, domain, status string) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO certificates (id, organization_id, domain_id, issuer, status, common_name)
		 VALUES (?, ?, '', 'letsencrypt', ?, ?)`,
		id, delOrgID, status, domain,
	); err != nil {
		t.Fatalf("insert cert: %v", err)
	}
}

func TestDeleteCertificateAsAdmin(t *testing.T) {
	svc, db := newDeleteTestService(t)
	insertCert(t, db, "cert-1", "delete.example.com", "issued")

	// Razad keeps its own copy of the files under <base>/live/<domain>.
	dir := filepath.Join(svc.baseDir, "live", "delete.example.com")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fullchain.pem"), []byte("cert"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := svc.Delete(context.Background(), delAdminID, delOrgID, "cert-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := svc.repo.FindByID("cert-1"); err == nil {
		t.Fatal("certificate row still exists")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("live directory still exists: %v", err)
	}
}

func TestDeleteCertificateRequiresAdmin(t *testing.T) {
	svc, db := newDeleteTestService(t)
	insertCert(t, db, "cert-2", "member.example.com", "issued")

	if err := svc.Delete(context.Background(), delMember, delOrgID, "cert-2"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("err = %v, want ErrForbidden", err)
	}
	if _, err := svc.repo.FindByID("cert-2"); err != nil {
		t.Fatalf("certificate should survive: %v", err)
	}
	if err := svc.Delete(context.Background(), delAdminID, "", "cert-2"); !errors.Is(err, ErrOrgRequired) {
		t.Fatalf("no-org err = %v, want ErrOrgRequired", err)
	}
}

func TestDeleteCertificateRefusesInProgress(t *testing.T) {
	svc, db := newDeleteTestService(t)
	insertCert(t, db, "cert-3", "issuing.example.com", "issuing")

	if err := svc.Delete(context.Background(), delAdminID, delOrgID, "cert-3"); !errors.Is(err, ErrInProgress) {
		t.Fatalf("err = %v, want ErrInProgress", err)
	}
	if _, err := svc.repo.FindByID("cert-3"); err != nil {
		t.Fatalf("certificate should survive: %v", err)
	}
	if err := svc.Delete(context.Background(), delAdminID, delOrgID, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing err = %v, want ErrNotFound", err)
	}
}

func TestDeleteHandler(t *testing.T) {
	svc, db := newDeleteTestService(t)
	insertCert(t, db, "cert-4", "handler.example.com", "issued")
	h := NewHandler(svc)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/ssl/certificates/cert-4", nil)
	req = req.WithContext(requestctx.WithUserID(req.Context(), delAdminID))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), delOrgID))
	rr := httptest.NewRecorder()
	h.Delete(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}

	insertCert(t, db, "cert-5", "handler2.example.com", "issued")
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/ssl/certificates/cert-5", nil)
	req = req.WithContext(requestctx.WithUserID(req.Context(), delMember))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), delOrgID))
	rr = httptest.NewRecorder()
	h.Delete(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("member status = %d, want 403", rr.Code)
	}
}
