package policies

import (
	"database/sql"
	"fmt"
	"time"
)

// Override is one organization's change to a policy's default value.
type Override struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Repository stores policy overrides per organization.
type Repository struct {
	db *sql.DB
}

// NewRepository creates the policy repository.
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

// List returns the overrides of one organization.
func (r *Repository) List(orgID string) ([]Override, error) {
	rows, err := r.db.Query(
		`SELECT key, value, updated_by, updated_at
		 FROM policy_overrides WHERE organization_id = ?
		 ORDER BY key`, orgID)
	if err != nil {
		return nil, fmt.Errorf("policies: list: %w", err)
	}
	defer rows.Close()

	hasil := make([]Override, 0, 4)
	for rows.Next() {
		var o Override
		if err := rows.Scan(&o.Key, &o.Value, &o.UpdatedBy, &o.UpdatedAt); err != nil {
			return nil, fmt.Errorf("policies: scan: %w", err)
		}
		hasil = append(hasil, o)
	}
	return hasil, rows.Err()
}

// Upsert writes one override, replacing an existing value for the same key.
func (r *Repository) Upsert(orgID, key, value, actorID string) error {
	_, err := r.db.Exec(
		`INSERT INTO policy_overrides (id, organization_id, key, value, updated_by, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, datetime('now'))
		 ON CONFLICT (organization_id, key)
		 DO UPDATE SET value = excluded.value,
		               updated_by = excluded.updated_by,
		               updated_at = datetime('now')`,
		orgID, key, value, actorID)
	if err != nil {
		return fmt.Errorf("policies: upsert: %w", err)
	}
	return nil
}

// Delete removes an override so the policy falls back to its default.
func (r *Repository) Delete(orgID, key string) (int64, error) {
	res, err := r.db.Exec(
		`DELETE FROM policy_overrides WHERE organization_id = ? AND key = ?`, orgID, key)
	if err != nil {
		return 0, fmt.Errorf("policies: delete: %w", err)
	}
	return res.RowsAffected()
}
