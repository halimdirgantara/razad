package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A deploy must not delete the only copy of an uploaded source.
func TestDeployPreservesUploadedSource(t *testing.T) {
	svc, h := setupUploadTest(t)
	app, err := svc.Create(testUserID, "", CreateAppRequest{ProjectID: testProjectID, Name: "f1-upload"})
	if err != nil {
		t.Fatal(err)
	}
	archive := makeTarGz(t, map[string]string{"index.js": "console.log('hello');"})
	req := uploadRequest(t, "/api/v1/apps/"+app.ID+"/upload", "app.tar.gz", archive, testUserID)
	rr := httptest.NewRecorder()
	h.Upload(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", rr.Code, rr.Body.String())
	}
	work := filepath.Join(svc.dataDir, "apps", app.ID)
	if _, err := os.Stat(filepath.Join(work, "index.js")); err != nil {
		t.Fatalf("precondition: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = svc.Deploy(ctx, testUserID, app.ID)

	if _, err := os.Stat(filepath.Join(work, "index.js")); err != nil {
		t.Fatalf("uploaded source disappeared after deploy: %v", err)
	}
}

// A failed clone must leave the previous release on disk.
func TestFailedClonePreservesPreviousRelease(t *testing.T) {
	svc, _ := setupUploadTest(t)
	app, err := svc.Create(testUserID, "", CreateAppRequest{
		ProjectID: testProjectID, Name: "f1-git",
		GitURL: "https://127.0.0.1:1/does-not-exist.git",
	})
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(svc.dataDir, "apps", app.ID)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(work, "previous-release.txt")
	if err := os.WriteFile(sentinel, []byte("still here"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = svc.Deploy(ctx, testUserID, app.ID)

	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("previous release disappeared after failed clone: %v", err)
	}
}
