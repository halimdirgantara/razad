package database

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"context"
	"database/sql"

	"github.com/razad/razad/internal/crypto"
	"github.com/razad/razad/internal/requestctx"
)

const otherDBUserID = "user-db-2"

// recordingAuditor writes the same row audit.Service would, without importing
// that package (which would create a test-only import cycle).
type recordingAuditor struct{ db *sql.DB }

func (r recordingAuditor) Record(ctx context.Context, actor, action, entityType, entityID string, metadata map[string]any) error {
	_, err := r.db.Exec(
		`INSERT INTO audit_events (id, actor_user_id, action, entity_type, entity_id, metadata_json, created_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, '{}', datetime('now'))`,
		actor, action, entityType, entityID,
	)
	return err
}

func setupCredentialService(t *testing.T) (*Service, string) {
	t.Helper()
	db := setupManagementTestDB(t)
	if _, err := db.Exec(
		`INSERT INTO users (id, name, email, password_hash, created_at, updated_at)
		 VALUES (?, ?, ?, ?, datetime('now'), datetime('now'))`,
		otherDBUserID, "Other DB User", "other-db@example.com", "hash",
	); err != nil {
		t.Fatalf("seed other user: %v", err)
	}
	enc, err := crypto.New("kredensial-test-key-1234567890")
	if err != nil {
		t.Fatalf("crypto: %v", err)
	}
	svc := NewService(NewRepository(db), &fakeRunner{}, t.TempDir())
	svc.SetEncrypter(enc)
	svc.SetAuditor(recordingAuditor{db: db})

	inst, err := svc.Create(testUserID, CreateRequest{Name: "Kredensial", Engine: "postgresql"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return svc, inst.ID
}

func TestRevealCredentialReturnsAndAudits(t *testing.T) {
	svc, id := setupCredentialService(t)

	var sebelum int
	if err := svc.repo.db.QueryRow(
		`SELECT COUNT(*) FROM audit_events WHERE action = 'database.reveal_credentials'`,
	).Scan(&sebelum); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if sebelum != 0 {
		t.Errorf("provisioning must not be audited as a reveal, got %d rows", sebelum)
	}

	creds, err := svc.RevealCredential(testUserID, id)
	if err != nil {
		t.Fatalf("RevealCredential: %v", err)
	}
	if creds.Password == "" {
		t.Fatal("password is empty after reveal")
	}
	if creds.Username == "" || creds.Host == "" {
		t.Fatalf("incomplete credentials: %+v", creds)
	}
	if !strings.Contains(creds.ConnectionString, creds.Password) {
		t.Errorf("connection string should embed the password, got %q", creds.ConnectionString)
	}

	var n int
	if err := svc.repo.db.QueryRow(
		`SELECT COUNT(*) FROM audit_events WHERE action = 'database.reveal_credentials' AND entity_id = ?`, id,
	).Scan(&n); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if n == 0 {
		t.Error("reveal was not audited")
	}
}

func TestRevealCredentialForeignUser(t *testing.T) {
	svc, id := setupCredentialService(t)
	if _, err := svc.RevealCredential(otherDBUserID, id); err != ErrNotFound {
		t.Fatalf("foreign reveal err = %v, want ErrNotFound", err)
	}
}

func TestCredentialsHandlerSendsNoStore(t *testing.T) {
	svc, id := setupCredentialService(t)
	h := NewHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/databases/"+id+"/credentials", nil)
	req = req.WithContext(requestctx.WithUserID(req.Context(), testUserID))
	rr := httptest.NewRecorder()
	h.Credentials(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	var body Credentials
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Password == "" {
		t.Error("handler returned an empty password")
	}

	foreign := httptest.NewRequest(http.MethodGet, "/api/v1/databases/"+id+"/credentials", nil)
	foreign = foreign.WithContext(requestctx.WithUserID(foreign.Context(), otherDBUserID))
	rr = httptest.NewRecorder()
	h.Credentials(rr, foreign)
	if rr.Code != http.StatusNotFound {
		t.Errorf("foreign status = %d, want 404", rr.Code)
	}
}
