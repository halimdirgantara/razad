package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUploadFailurePreservesPreviousSource(t *testing.T) {
	svc, h := setupUploadTest(t)
	app, err := svc.Create(testUserID, "", CreateAppRequest{ProjectID: testProjectID, Name: "atomic-upload"})
	if err != nil {
		t.Fatal(err)
	}
	good := makeTarGz(t, map[string]string{"old.txt": "keep me"})
	req := uploadRequest(t, "/api/v1/apps/"+app.ID+"/upload", "app.tar.gz", good, testUserID)
	rr := httptest.NewRecorder()
	h.Upload(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("first upload: %d %s", rr.Code, rr.Body.String())
	}
	work := filepath.Join(svc.dataDir, "apps", app.ID)

	bad := []byte("this is not a gzip archive")
	req = uploadRequest(t, "/api/v1/apps/"+app.ID+"/upload", "app.tar.gz", bad, testUserID)
	rr = httptest.NewRecorder()
	h.Upload(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("corrupt upload: %d %s", rr.Code, rr.Body.String())
	}
	if _, err := os.Stat(filepath.Join(work, "old.txt")); err != nil {
		t.Fatalf("old source disappeared after a rejected upload: %v", err)
	}
}

func TestDeleteRemovesDerivedAppFiles(t *testing.T) {
	svc, _ := setupUploadTest(t)
	app, err := svc.Create(testUserID, "", CreateAppRequest{ProjectID: testProjectID, Name: "delete-cleanup"})
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{
		filepath.Join(svc.dataDir, "apps", app.ID, "index.js"),
		filepath.Join(svc.dataDir, "apps", app.ID+".prev", "index.js"),
		filepath.Join(svc.dataDir, "apps", app.ID+".stage-deploy", "index.js"),
		filepath.Join(svc.dataDir, "appenv", app.ID+".env"),
		filepath.Join(svc.dataDir, "appdata", app.ID+".sqlite"),
		filepath.Join(svc.dataDir, "logs", app.ID, "output.log"),
	}
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("APP_KEY=secret"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := svc.Delete(context.Background(), testUserID, app.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("derived file still exists after delete: %s", path)
		}
	}
}

func TestUploadRejectsGitBackedApp(t *testing.T) {
	svc, h := setupUploadTest(t)
	app, err := svc.Create(testUserID, "", CreateAppRequest{
		ProjectID: testProjectID, Name: "git-upload", GitURL: "https://example.test/repo.git",
	})
	if err != nil {
		t.Fatal(err)
	}
	archive := makeTarGz(t, map[string]string{"index.js": "console.log('x')"})
	req := uploadRequest(t, "/api/v1/apps/"+app.ID+"/upload", "app.tar.gz", archive, testUserID)
	rr := httptest.NewRecorder()
	h.Upload(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("upload to git app = %d %s, want 409", rr.Code, rr.Body.String())
	}
}
