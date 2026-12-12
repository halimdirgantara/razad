package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/crypto"
)

// makeTarGz produces an in-memory tar.gz archive containing the given files.
func makeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header: %v", err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("tar write: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func randomKey(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func newTestCrypto(t *testing.T) *crypto.Encrypter {
	t.Helper()
	enc, err := crypto.New(randomKey(t))
	if err != nil {
		t.Fatalf("crypto.New: %v", err)
	}
	return enc
}

func seedOrgProject(t *testing.T, db interface {
	Exec(query string, args ...any) (sqlResult, error)
}) {
	// placeholder to keep diff small
}

type sqlResult interface {
	LastInsertId() (int64, error)
	RowsAffected() (int64, error)
}

func setupUploadTest(t *testing.T) (*Service, *Handler) {
	t.Helper()
	db := setupTestDB(t)
	repo := NewRepository(db)
	enc := newTestCrypto(t)
	dataDir := t.TempDir()
	svc := NewService(repo, nil, enc, dataDir)
	return svc, NewHandler(svc)
}

func uploadRequest(t *testing.T, url, filename string, content []byte, userID string) *http.Request {
	t.Helper()
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	w, _ := mw.CreateFormFile("archive", filename)
	_, _ = w.Write(content)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, url, body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, userID))
}

func TestUploadHandlerAcceptsTarGz(t *testing.T) {
	svc, h := setupUploadTest(t)

	// setupUploadTest calls setupTestDB which seeds testUserID as admin of testOrgID/testProjectID.
	app, err := svc.Create(testUserID, "", CreateAppRequest{ProjectID: testProjectID, Name: "upload-test"})
	if err != nil {
		t.Fatalf("Create app: %v", err)
	}

	archive := makeTarGz(t, map[string]string{
		"index.js":  "console.log('hello');",
		"README.md": "# test",
	})

	req := uploadRequest(t, "/api/v1/apps/"+app.ID+"/upload", "app.tar.gz", archive, testUserID)
	rr := httptest.NewRecorder()
	h.Upload(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}

	workDir := filepath.Join(svc.dataDir, "apps", app.ID)
	if _, err := os.Stat(filepath.Join(workDir, "index.js")); err != nil {
		t.Errorf("index.js missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "README.md")); err != nil {
		t.Errorf("README.md missing: %v", err)
	}

	got, _ := svc.Get(testUserID, app.ID)
	if got.SourceType != "upload" {
		t.Errorf("source_type: %s", got.SourceType)
	}
}

func TestUploadHandlerRejectsUnknownExtension(t *testing.T) {
	svc, h := setupUploadTest(t)
	app, _ := svc.Create(testUserID, "", CreateAppRequest{ProjectID: testProjectID, Name: "x"})

	req := uploadRequest(t, "/api/v1/apps/"+app.ID+"/upload", "foo.exe", []byte("not an archive"), testUserID)
	rr := httptest.NewRecorder()
	h.Upload(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d body=%s", rr.Code, rr.Body.String())
	}
}

func TestUploadHandlerNotFound(t *testing.T) {
	_, h := setupUploadTest(t)

	archive := makeTarGz(t, map[string]string{"a": "b"})
	req := uploadRequest(t, "/api/v1/apps/missing-id/upload", "app.tar.gz", archive, testUserID)
	rr := httptest.NewRecorder()
	h.Upload(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rr.Code)
	}
}

func TestUploadHandlerUnauthenticated(t *testing.T) {
	_, h := setupUploadTest(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/abc/upload", nil)
	rr := httptest.NewRecorder()
	h.Upload(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rr.Code)
	}
}

func TestUploadHandlerRejectsNonPOST(t *testing.T) {
	_, h := setupUploadTest(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/abc/upload", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, testUserID))
	rr := httptest.NewRecorder()
	h.Upload(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rr.Code)
	}
}

func TestUploadHandlerMissingArchiveField(t *testing.T) {
	svc, h := setupUploadTest(t)
	app, _ := svc.Create(testUserID, "", CreateAppRequest{ProjectID: testProjectID, Name: "x"})

	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	mw.Close() // no archive field

	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/"+app.ID+"/upload", body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, testUserID))
	rr := httptest.NewRecorder()
	h.Upload(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestTarPathTraversalRejected(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: "../../etc/passwd", Mode: 0o644, Size: 5}
	_ = tw.WriteHeader(hdr)
	_, _ = tw.Write([]byte("pwned"))
	_ = tw.Close()
	_ = gz.Close()

	dir := t.TempDir()
	archivePath := filepath.Join(dir, "bad.tar.gz")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	if err := untarGz(archivePath, dir); err == nil {
		t.Error("expected error for path traversal")
	}
}

func TestTarAbsolutePathRejected(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: "/etc/passwd", Mode: 0o644, Size: 5}
	_ = tw.WriteHeader(hdr)
	_, _ = tw.Write([]byte("pwned"))
	_ = tw.Close()
	_ = gz.Close()

	dir := t.TempDir()
	archivePath := filepath.Join(dir, "bad.tar.gz")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	if err := untarGz(archivePath, dir); err == nil {
		t.Error("expected error for absolute path")
	}
}

func TestEnvKeyDeleteRemovesSingleKey(t *testing.T) {
	svc, h := setupUploadTest(t)
	app, _ := svc.Create(testUserID, "", CreateAppRequest{ProjectID: testProjectID, Name: "x"})

	if err := svc.SetEnvVars(testUserID, app.ID, []EnvVarInput{
		{Key: "KEEP", Value: "yes"},
		{Key: "DELETE_ME", Value: "no"},
	}); err != nil {
		t.Fatalf("set env: %v", err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/apps/"+app.ID+"/env/DELETE_ME", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, testUserID))
	rr := httptest.NewRecorder()
	h.EnvKey(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d body=%s", rr.Code, rr.Body.String())
	}

	keys, _ := svc.GetEnvVarKeys(testUserID, app.ID)
	if len(keys) != 1 {
		t.Errorf("expected 1 env var, got %d", len(keys))
	}
}

func TestEnvKeyDeleteInvalidPath(t *testing.T) {
	_, h := setupUploadTest(t)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/apps/abc/notenv/foo", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, testUserID))
	rr := httptest.NewRecorder()
	h.EnvKey(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", rr.Code)
	}
}

func TestEnvKeyDeleteRejectsNonDELETE(t *testing.T) {
	_, h := setupUploadTest(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/abc/env/foo", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, testUserID))
	rr := httptest.NewRecorder()
	h.EnvKey(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rr.Code)
	}
}

func TestExtractArchiveRejectsBadExtension(t *testing.T) {
	if err := extractArchive("/tmp/foo", "foo.bin", t.TempDir()); err == nil {
		t.Error("expected error for unsupported extension")
	}
}
