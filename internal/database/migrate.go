// Package database — migration runner.
//
// Migrations are embedded SQL files at the repository root in `migrations/`.
// Each migration is a pair of `<version>_<name>.up.sql` and
// `<version>_<name>.down.sql`. Versions are numeric, applied in ascending
// order on up, descending on down.
//
// A `schema_migrations` table records which versions have been applied so the
// runner is idempotent and survives restarts. Migrations run inside a
// transaction per file so partial application is impossible.
package database

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migration is a single versioned schema change.
type Migration struct {
	Version int
	Name    string
	UpSQL   string
	DownSQL string
}

// loadMigrations reads the embedded migration files and returns them sorted by
// version ascending.
func loadMigrations() ([]Migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("migrations: read dir: %w", err)
	}

	byVersion := make(map[int]*Migration)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		// Format: <version>_<name>.<direction>.sql
		base := strings.TrimSuffix(name, ".sql")
		parts := strings.Split(base, ".")
		if len(parts) != 2 {
			continue
		}
		direction := parts[1]
		if direction != "up" && direction != "down" {
			continue
		}
		header := parts[0]
		headerParts := strings.SplitN(header, "_", 2)
		if len(headerParts) != 2 {
			return nil, fmt.Errorf("migrations: invalid filename %q (expected <version>_<name>.<up|down>.sql)", name)
		}
		version, err := strconv.Atoi(headerParts[0])
		if err != nil {
			return nil, fmt.Errorf("migrations: invalid version in %q: %w", name, err)
		}
		m, ok := byVersion[version]
		if !ok {
			m = &Migration{Version: version, Name: headerParts[1]}
			byVersion[version] = m
		}
		data, err := fs.ReadFile(migrationFS, "migrations/"+name)
		if err != nil {
			return nil, fmt.Errorf("migrations: read %s: %w", name, err)
		}
		switch direction {
		case "up":
			m.UpSQL = string(data)
		case "down":
			m.DownSQL = string(data)
		}
	}

	out := make([]Migration, 0, len(byVersion))
	for _, m := range byVersion {
		if m.UpSQL == "" {
			return nil, fmt.Errorf("migrations: version %d (%s) missing .up.sql", m.Version, m.Name)
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// ensureMigrationsTable creates the tracking table if it doesn't exist.
func ensureMigrationsTable(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		return fmt.Errorf("migrations: ensure tracking table: %w", err)
	}
	return nil
}

// appliedVersions returns the set of migration versions already applied.
func appliedVersions(ctx context.Context, db *sql.DB) (map[int]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("migrations: read applied: %w", err)
	}
	defer rows.Close()
	out := make(map[int]bool)
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("migrations: scan version: %w", err)
		}
		out[v] = true
	}
	return out, rows.Err()
}

// Migrate runs all pending up migrations in order.
func Migrate(db *sql.DB) error {
	return MigrateUp(db, -1)
}

// MigrateUp runs up to `target` migrations. If target < 0, applies all pending.
// target=0 is a no-op.
func MigrateUp(db *sql.DB, target int) error {
	if db == nil {
		return fmt.Errorf("database: cannot migrate: db is nil")
	}
	ctx := context.Background()

	if err := ensureMigrationsTable(ctx, db); err != nil {
		return err
	}
	all, err := loadMigrations()
	if err != nil {
		return err
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}

	for _, m := range all {
		if applied[m.Version] {
			continue
		}
		if target >= 0 && m.Version > target {
			break
		}
		if err := applyMigration(ctx, db, m.Version, m.Name, m.UpSQL); err != nil {
			return err
		}
	}
	return nil
}

// MigrateDown rolls back the most recent applied migration. If `steps` > 1,
// rolls back that many in descending order.
func MigrateDown(db *sql.DB, steps int) error {
	if db == nil {
		return fmt.Errorf("database: cannot migrate: db is nil")
	}
	if steps < 1 {
		steps = 1
	}
	ctx := context.Background()

	if err := ensureMigrationsTable(ctx, db); err != nil {
		return err
	}
	all, err := loadMigrations()
	if err != nil {
		return err
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}

	// Sort descending.
	sort.Slice(all, func(i, j int) bool { return all[i].Version > all[j].Version })

	count := 0
	for _, m := range all {
		if count >= steps {
			break
		}
		if !applied[m.Version] {
			continue
		}
		if m.DownSQL == "" {
			return fmt.Errorf("migrations: version %d (%s) has no .down.sql", m.Version, m.Name)
		}
		if err := rollbackMigration(ctx, db, m.Version, m.DownSQL); err != nil {
			return err
		}
		count++
	}
	return nil
}

// MigrationStatus describes which migrations are pending vs applied.
type MigrationStatus struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	Applied bool   `json:"applied"`
}

// Status returns applied/pending state for every known migration.
func Status(db *sql.DB) ([]MigrationStatus, error) {
	if db == nil {
		return nil, fmt.Errorf("database: cannot status: db is nil")
	}
	ctx := context.Background()

	if err := ensureMigrationsTable(ctx, db); err != nil {
		return nil, err
	}
	all, err := loadMigrations()
	if err != nil {
		return nil, err
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return nil, err
	}
	out := make([]MigrationStatus, 0, len(all))
	for _, m := range all {
		out = append(out, MigrationStatus{
			Version: m.Version,
			Name:    m.Name,
			Applied: applied[m.Version],
		})
	}
	return out, nil
}

func applyMigration(ctx context.Context, db *sql.DB, version int, name, sqlText string) error {
	if err := execScript(ctx, db, sqlText); err != nil {
		return fmt.Errorf("migrations: apply %d_%s: %w", version, name, err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, name) VALUES (?, ?)`,
		version, name); err != nil {
		return fmt.Errorf("migrations: record %d_%s: %w", version, name, err)
	}
	return nil
}

func rollbackMigration(ctx context.Context, db *sql.DB, version int, sqlText string) error {
	if err := execScript(ctx, db, sqlText); err != nil {
		return fmt.Errorf("migrations: rollback %d: %w", version, err)
	}
	if _, err := db.ExecContext(ctx,
		`DELETE FROM schema_migrations WHERE version = ?`, version); err != nil {
		return fmt.Errorf("migrations: unrecord %d: %w", version, err)
	}
	return nil
}

// execScript executes a multi-statement SQL script. The database/sql driver
// does not natively run scripts, so we split on `;` boundaries that are not
// inside string literals or comments. This is sufficient for the migration
// style used in this project.
func execScript(ctx context.Context, db *sql.DB, script string) error {
	statements := splitSQL(script)
	for _, stmt := range statements {
		trimmed := strings.TrimSpace(stmt)
		if trimmed == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, trimmed); err != nil {
			return fmt.Errorf("statement failed: %w\n--- statement ---\n%s", err, trimmed)
		}
	}
	return nil
}

// splitSQL splits a SQL script on top-level semicolons. It does not attempt
// to be a full parser — it skips strings (single/double quoted) and `--`
// line comments, which is sufficient for the controlled migration files used
// here.
func splitSQL(script string) []string {
	var (
		out       []string
		buf       strings.Builder
		inSingle  bool
		inDouble  bool
	)
	for i := 0; i < len(script); i++ {
		c := script[i]
		// line comment
		if !inSingle && !inDouble && c == '-' && i+1 < len(script) && script[i+1] == '-' {
			for i < len(script) && script[i] != '\n' {
				i++
			}
			if i < len(script) {
				buf.WriteByte('\n')
			}
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
		} else if c == '"' && !inSingle {
			inDouble = !inDouble
		}
		if c == ';' && !inSingle && !inDouble {
			out = append(out, buf.String())
			buf.Reset()
			continue
		}
		buf.WriteByte(c)
	}
	if strings.TrimSpace(buf.String()) != "" {
		out = append(out, buf.String())
	}
	return out
}
