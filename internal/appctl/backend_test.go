package appctl

import (
	"os"
	"path/filepath"
	"testing"
)

type fakeUsers struct{ created map[string]bool }

func (f *fakeUsers) Ensure(id string) (int, int, error) {
	if f.created == nil {
		f.created = map[string]bool{}
	}
	f.created[id] = true
	return 200001, 200001, nil
}
func (f *fakeUsers) Remove(id string) error { delete(f.created, id); return nil }

func newTestBackend(t *testing.T) *Backend {
	t.Helper()
	users := &fakeUsers{}
	b, err := NewBackend(t.TempDir(), users)
	if err != nil {
		t.Fatal(err)
	}
	b.Chown = func(string, int, int) error { return nil }
	return b
}

func TestBackendPrepareAndReplaceSource(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	inbox := b.Paths.inboxSource(testAppID)
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inbox, "index.js"), []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.ReplaceSource(testAppID); err != nil {
		t.Fatalf("ReplaceSource: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.Paths.source(testAppID), "index.js")); err != nil {
		t.Fatalf("source not imported: %v", err)
	}

	if err := os.MkdirAll(inbox, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inbox, "index.js"), []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.ReplaceSource(testAppID); err != nil {
		t.Fatalf("second ReplaceSource: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.Paths.previousSource(testAppID), "index.js")); err != nil {
		t.Fatalf("previous source missing: %v", err)
	}
}

func TestBackendRejectsSymlinkInbox(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	inbox := b.Paths.inboxSource(testAppID)
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(inbox, "leak")); err != nil {
		t.Fatal(err)
	}
	if err := b.ReplaceSource(testAppID); err == nil {
		t.Fatal("expected symlink rejection")
	}
}

func TestBackendCreateReleaseSnapshotRemove(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	src := b.Paths.source(testAppID)
	if err := os.Chmod(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte("package main"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.CreateRelease(testAppID, testDeploymentID); err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.Paths.release(testAppID, testDeploymentID), "main.go")); err != nil {
		t.Fatalf("release copy missing: %v", err)
	}

	db := b.Paths.appData(testAppID)
	if err := os.WriteFile(db, []byte("sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := b.SnapshotData(testAppID)
	if err != nil {
		t.Fatalf("SnapshotData: %v", err)
	}
	if data, err := os.ReadFile(snapshot); err != nil || string(data) != "sqlite" {
		t.Fatalf("snapshot bad: %q %v", data, err)
	}

	if err := b.Remove(testAppID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(b.Paths.appDir(testAppID)); !os.IsNotExist(err) {
		t.Fatalf("app dir still exists: %v", err)
	}
}
