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
	first, err := svc.bootstrapLaravel("a1", 0, "", work)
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
	second, err := svc.bootstrapLaravel("a1", 0, "", work)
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

func TestBootstrapLaravelUsesDomainBaseURL(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "apps", "a2")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	svc := &Service{dataDir: root}
	env, err := svc.bootstrapLaravel("a2", 3007, "https://app.example.id", work)
	if err != nil {
		t.Fatal(err)
	}
	if env["APP_URL"] != "https://app.example.id" {
		t.Fatalf("APP_URL = %q", env["APP_URL"])
	}
}

func TestNormalizeStartCommand(t *testing.T) {
	if got := normalizeStartCommand("php artisan serve --host=0.0.0.0 --port=8000"); got != "php artisan serve --host=127.0.0.1 --port=${PORT:-8000}" {
		t.Fatalf("laravel: %q", got)
	}
	if got := normalizeStartCommand("npm run dev -- --host 0.0.0.0 --port=3000"); got != "" {
		t.Fatalf("dev: %q", got)
	}
}
