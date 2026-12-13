// Package database provides database connection management.
//
// Schema management lives in migrate.go. Migrations are embedded at compile
// time from internal/database/migrations/ and applied in ascending version
// order. Use Migrate(db) to apply all pending migrations.
package database

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/razad/razad/internal/config"
)

// Open opens a database connection based on the provided config.
func Open(cfg config.DatabaseConfig) (*sql.DB, error) {
	driver := cfg.Driver
	if driver == "" {
		driver = "sqlite3"
	}

	db, err := sql.Open(driver, cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("database: failed to open %s: %w", driver, err)
	}

	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	if cfg.ConnMaxLifetimeSeconds > 0 {
		db.SetConnMaxLifetime(time.Duration(cfg.ConnMaxLifetimeSeconds) * time.Second)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("database: ping failed: %w", err)
	}
	if driver == "sqlite3" {
		secureSQLiteFiles(cfg.DSN)
	}

	return db, nil
}

// secureSQLiteFiles tightens the database and its WAL sidecars. SQLite creates
// them with the process umask, which is often 0644.
func secureSQLiteFiles(dsn string) {
	path := strings.TrimPrefix(dsn, "file:")
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if path == "" || path == ":memory:" {
		return
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Chmod(name, 0o600)
	}
}
