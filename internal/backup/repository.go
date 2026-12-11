package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNotFound is returned when a backup row does not exist.
var ErrNotFound = errors.New("backup: not found")

// Repository stores backup metadata in the daemon database.
type Repository struct {
	db *sql.DB
}

// NewRepository wraps a database handle.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const kolom = `id, kind, filename, size_bytes, status, created_at, finished_at, error`

// Create inserts a backup row in the running state and returns its id.
func (r *Repository) Create(kind, filename string, now time.Time) (string, error) {
	var id string
	err := r.db.QueryRow(
		`INSERT INTO backups (id, kind, filename, status, created_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?)
		 RETURNING id`,
		kind, filename, StatusRunning, now.Unix(),
	).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("backup: create: %w", err)
	}
	return id, nil
}

// Finish closes a backup row with its outcome.
func (r *Repository) Finish(id string, size int64, status, errMsg string, now time.Time) error {
	_, err := r.db.Exec(
		`UPDATE backups SET status = ?, size_bytes = ?, error = ?, finished_at = ? WHERE id = ?`,
		status, size, errMsg, now.Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("backup: finish: %w", err)
	}
	return nil
}

// List returns the newest backups first.
func (r *Repository) List(limit int) ([]Backup, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(
		`SELECT `+kolom+` FROM backups ORDER BY created_at DESC, id DESC LIMIT ?`, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("backup: list: %w", err)
	}
	defer rows.Close()

	out := []Backup{}
	for rows.Next() {
		b, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// FindByID loads one backup.
func (r *Repository) FindByID(id string) (*Backup, error) {
	row := r.db.QueryRow(`SELECT `+kolom+` FROM backups WHERE id = ?`, id)
	b, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

// Delete removes the row and answers the filename so the caller can unlink it.
func (r *Repository) Delete(id string) (string, error) {
	var filename string
	err := r.db.QueryRow(`DELETE FROM backups WHERE id = ? RETURNING filename`, id).Scan(&filename)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("backup: delete: %w", err)
	}
	return filename, nil
}

// Prune keeps the newest keep rows and returns the filenames it removed.
func (r *Repository) Prune(keep int) ([]string, error) {
	if keep < 1 {
		return nil, nil
	}
	rows, err := r.db.Query(
		`DELETE FROM backups WHERE id IN (
		   SELECT id FROM backups ORDER BY created_at DESC, id DESC LIMIT -1 OFFSET ?
		 ) RETURNING filename`, keep,
	)
	if err != nil {
		return nil, fmt.Errorf("backup: prune: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scan(row scanner) (*Backup, error) {
	b := &Backup{}
	var created int64
	var finished sql.NullInt64
	var errMsg sql.NullString
	if err := row.Scan(&b.ID, &b.Kind, &b.Filename, &b.SizeBytes, &b.Status, &created, &finished, &errMsg); err != nil {
		return nil, err
	}
	b.CreatedAt = time.Unix(created, 0).UTC()
	if finished.Valid {
		t := time.Unix(finished.Int64, 0).UTC()
		b.FinishedAt = &t
	}
	b.Error = errMsg.String
	return b, nil
}

// MarkInterrupted closes rows left in the running state by a daemon that
// stopped mid-backup, so the panel never shows a phantom "running" archive.
func (r *Repository) MarkInterrupted(now time.Time) (int64, error) {
	res, err := r.db.Exec(
		`UPDATE backups SET status = ?, error = ?, finished_at = ?
		 WHERE status = ?`,
		StatusFailed, "interrupted: daemon stopped during the backup", now.Unix(), StatusRunning,
	)
	if err != nil {
		return 0, fmt.Errorf("backup: mark interrupted: %w", err)
	}
	return res.RowsAffected()
}
