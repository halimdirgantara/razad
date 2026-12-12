package ai

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNoSettings is returned when a user has not configured a provider yet.
var ErrNoSettings = errors.New("ai: no provider configured")

// Row is the stored configuration; the API key stays encrypted here.
type Row struct {
	UserID    string
	Provider  string
	BaseURL   string
	Model     string
	KeyEnc    string
	Enabled   bool
	UpdatedAt time.Time
}

// Repository persists one AI configuration per user.
type Repository struct {
	db *sql.DB
}

// NewRepository creates the AI settings repository.
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

// Get returns the user's configuration.
func (r *Repository) Get(userID string) (*Row, error) {
	var row Row
	var enabled int
	err := r.db.QueryRow(
		`SELECT user_id, provider, base_url, model, api_key_enc, enabled, updated_at
		 FROM ai_settings WHERE user_id = ?`, userID).
		Scan(&row.UserID, &row.Provider, &row.BaseURL, &row.Model, &row.KeyEnc, &enabled, &row.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSettings
	}
	if err != nil {
		return nil, fmt.Errorf("ai: get settings: %w", err)
	}
	row.Enabled = enabled == 1
	return &row, nil
}

// Save inserts or replaces the user's configuration.
func (r *Repository) Save(row Row) error {
	_, err := r.db.Exec(
		`INSERT INTO ai_settings (user_id, provider, base_url, model, api_key_enc, enabled, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, datetime('now'))
		 ON CONFLICT (user_id)
		 DO UPDATE SET provider = excluded.provider,
		               base_url = excluded.base_url,
		               model = excluded.model,
		               api_key_enc = excluded.api_key_enc,
		               enabled = excluded.enabled,
		               updated_at = datetime('now')`,
		row.UserID, row.Provider, row.BaseURL, row.Model, row.KeyEnc, boolInt(row.Enabled))
	if err != nil {
		return fmt.Errorf("ai: save settings: %w", err)
	}
	return nil
}

// Clear removes the user's configuration and with it the stored key.
func (r *Repository) Clear(userID string) error {
	if _, err := r.db.Exec(`DELETE FROM ai_settings WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("ai: clear settings: %w", err)
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
