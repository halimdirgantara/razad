package database

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/razad/razad/internal/config"
)

func TestSplitSQL(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		expect int
	}{
		{"empty", "", 0},
		{"one", "CREATE TABLE foo (id INT);", 1},
		{"two", "CREATE TABLE foo (id INT); CREATE TABLE bar (id INT);", 2},
		{"semicolon-in-string", "INSERT INTO foo VALUES ('a;b');", 1},
		{"line-comment", "-- this is a comment\nCREATE TABLE foo (id INT);\n-- another\nCREATE TABLE bar (id INT);", 2},
		{"trailing-semicolon", "CREATE TABLE foo (id INT);", 1},
		{"trailing-newline", "CREATE TABLE foo (id INT);\n", 1},
		{"whitespace-only", "   \n\n  ", 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := splitSQL(c.input)
			if len(got) != c.expect {
				t.Fatalf("expected %d statements, got %d", c.expect, len(got))
			}
		})
	}
}

func TestLoadMigrations(t *testing.T) {
	migs, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	if len(migs) == 0 {
		t.Fatal("expected at least one migration")
	}
	for i := 1; i < len(migs); i++ {
		if migs[i].Version <= migs[i-1].Version {
			t.Fatalf("migrations not ascending: %d then %d", migs[i-1].Version, migs[i].Version)
		}
	}
	for _, m := range migs {
		if m.UpSQL == "" {
			t.Errorf("migration %d (%s) missing UpSQL", m.Version, m.Name)
		}
	}
	found := false
	for _, m := range migs {
		if m.Version == 1 && m.Name == "init" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected migration 1 named 'init'")
	}
}

func sqliteTestConfig(t *testing.T) config.DatabaseConfig {
	t.Helper()
	dir := t.TempDir()
	dsn := filepath.Join(dir, "test.db")
	dsn = "file:" + strings.ReplaceAll(dsn, "\\", "/") + "?_busy_timeout=5000"
	return config.DatabaseConfig{
		Driver:                "sqlite3",
		DSN:                   dsn,
		MaxOpenConns:          1,
		MaxIdleConns:          1,
		ConnMaxLifetimeSeconds: 60,
	}
}

func TestMigrateUpAndDown(t *testing.T) {
	cfg := sqliteTestConfig(t)
	db, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate up: %v", err)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count == 0 {
		t.Fatal("expected schema_migrations rows after Migrate")
	}

	if _, err := db.Exec(`SELECT 1 FROM users LIMIT 0`); err != nil {
		t.Fatalf("users table missing: %v", err)
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("idempotent Migrate: %v", err)
	}

	// Roll back every migration to verify all down scripts are sane.
	if err := MigrateDown(db, count); err != nil {
		t.Fatalf("MigrateDown: %v", err)
	}

	if _, err := db.Exec(`SELECT 1 FROM users LIMIT 0`); err == nil {
		t.Fatal("users table should be gone after rollback")
	}

	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected schema_migrations empty, got %d", count)
	}
}

func TestMigrationStatus(t *testing.T) {
	cfg := sqliteTestConfig(t)
	db, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	status, err := Status(db)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	for _, s := range status {
		if s.Applied {
			t.Errorf("version %d should not be applied yet", s.Version)
		}
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	status, err = Status(db)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	for _, s := range status {
		if !s.Applied {
			t.Errorf("version %d should be applied after Migrate", s.Version)
		}
	}
}

func TestMigrateUpTarget(t *testing.T) {
	cfg := sqliteTestConfig(t)
	db, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if err := MigrateUp(db, 1); err != nil {
		t.Fatalf("MigrateUp target: %v", err)
	}
	if _, err := db.Exec(`SELECT 1 FROM users LIMIT 0`); err != nil {
		t.Fatalf("users should exist after MigrateUp(1): %v", err)
	}
}

func TestStatusEmptyDB(t *testing.T) {
	cfg := sqliteTestConfig(t)
	db, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if _, err := Status(db); err != nil {
		t.Fatalf("Status on empty DB: %v", err)
	}
}

func TestMigrateDownZeroSteps(t *testing.T) {
	cfg := sqliteTestConfig(t)
	db, err := Open(cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	// steps=0 should default to 1.
	if err := MigrateDown(db, 0); err != nil {
		t.Fatalf("MigrateDown(0): %v", err)
	}
}
