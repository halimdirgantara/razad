package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootstrapLaravelCreatesStableEnv(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "apps", "a1")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".env.example"), []byte("APP_NAME=Laravel\nDB_CONNECTION=mysql\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := &Service{dataDir: root}
	first, err := svc.bootstrapLaravel("a1", 0, work)
	if err != nil {
		t.Fatal(err)
	}
	key := first["APP_KEY"]
	if !strings.HasPrefix(key, "base64:") {
		t.Fatalf("app key: %q", key)
	}
	if first["DB_CONNECTION"] != "sqlite" {
		t.Fatalf("db: %+v", first)
	}
	if _, err := os.Stat(first["DB_DATABASE"]); err != nil {
		t.Fatalf("database file not created: %v", err)
	}
	// A redeploy reuses the persisted key instead of rotating it.
	os.Remove(filepath.Join(work, ".env"))
	second, err := svc.bootstrapLaravel("a1", 0, work)
	if err != nil {
		t.Fatal(err)
	}
	if second["APP_KEY"] != key {
		t.Fatalf("app key rotated: %q -> %q", key, second["APP_KEY"])
	}
	raw, _ := os.ReadFile(filepath.Join(work, ".env"))
	if !strings.Contains(string(raw), "APP_KEY="+key) {
		t.Fatalf(".env missing key:\n%s", raw)
	}
}
