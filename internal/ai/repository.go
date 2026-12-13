package ai

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrNoSettings is returned when a user has not configured a provider yet.
var ErrNoSettings = errors.New("ai: no provider configured")

// Row is the stored configuration; the API key stays encrypted here.
type Row struct {
	OrgID     string
	Provider  string
	BaseURL   string
	Model     string
	KeyEnc    string
	Enabled   bool
	UpdatedAt time.Time
}

// Message is one stored chat turn. Tools is the JSON trace of tool calls.
type Message struct {
	ID        string      `json:"id"`
	Role      string      `json:"role"`
	Text      string      `json:"text"`
	Tools     []ToolTrace `json:"tools,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
}

// Repository persists one AI configuration per organization and the chat
// history per user inside that organization.
type Repository struct {
	db *sql.DB
}

// NewRepository creates the AI settings repository.
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

// Get returns the organization's configuration.
func (r *Repository) Get(orgID string) (*Row, error) {
	var row Row
	var enabled int
	err := r.db.QueryRow(
		`SELECT organization_id, provider, base_url, model, api_key_enc, enabled, updated_at
		 FROM ai_org_settings WHERE organization_id = ?`, orgID).
		Scan(&row.OrgID, &row.Provider, &row.BaseURL, &row.Model, &row.KeyEnc, &enabled, &row.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSettings
	}
	if err != nil {
		return nil, fmt.Errorf("ai: get settings: %w", err)
	}
	row.Enabled = enabled == 1
	return &row, nil
}

// Save inserts or replaces the organization's configuration.
func (r *Repository) Save(row Row) error {
	_, err := r.db.Exec(
		`INSERT INTO ai_org_settings (organization_id, provider, base_url, model, api_key_enc, enabled, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, datetime('now'))
		 ON CONFLICT (organization_id)
		 DO UPDATE SET provider = excluded.provider,
		               base_url = excluded.base_url,
		               model = excluded.model,
		               api_key_enc = excluded.api_key_enc,
		               enabled = excluded.enabled,
		               updated_at = datetime('now')`,
		row.OrgID, row.Provider, row.BaseURL, row.Model, row.KeyEnc, boolInt(row.Enabled))
	if err != nil {
		return fmt.Errorf("ai: save settings: %w", err)
	}
	return nil
}

// Clear removes the organization's configuration and with it the stored key.
func (r *Repository) Clear(orgID string) error {
	if _, err := r.db.Exec(`DELETE FROM ai_org_settings WHERE organization_id = ?`, orgID); err != nil {
		return fmt.Errorf("ai: clear settings: %w", err)
	}
	return nil
}

// Append stores one turn and returns its id.
func (r *Repository) Append(userID, orgID, role, text string, tools []ToolTrace) (string, error) {
	raw, err := json.Marshal(tools)
	if err != nil {
		return "", err
	}
	var id string
	err = r.db.QueryRow(
		`INSERT INTO ai_messages (id, user_id, organization_id, role, text, tools_json)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, ?) RETURNING id`,
		userID, orgID, role, text, string(raw)).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("ai: append message: %w", err)
	}
	return id, nil
}

// History returns the newest limit messages for this user in this organization,
// oldest first so they can be fed to the model directly.
func (r *Repository) History(userID, orgID string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(
		`SELECT id, role, text, tools_json, created_at
		 FROM ai_messages WHERE user_id = ? AND organization_id = ?
		 ORDER BY created_at DESC, rowid DESC LIMIT ?`, userID, orgID, limit)
	if err != nil {
		return nil, fmt.Errorf("ai: history: %w", err)
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var raw string
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &raw, &m.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &m.Tools)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// ClearHistory removes this user's turns in this organization.
func (r *Repository) ClearHistory(userID, orgID string) error {
	_, err := r.db.Exec(`DELETE FROM ai_messages WHERE user_id = ? AND organization_id = ?`, userID, orgID)
	if err != nil {
		return fmt.Errorf("ai: clear history: %w", err)
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
