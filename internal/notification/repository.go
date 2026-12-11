package notification

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound is returned when a channel does not exist.
var ErrNotFound = errors.New("notification: channel not found")

// Repository stores channels in the daemon database.
type Repository struct {
	db *sql.DB
}

// NewRepository wraps a database handle.
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const kolom = `id, name, kind, url_encrypted, url_hint, events, enabled, last_status, last_sent_at, created_at`

// Create inserts a channel and returns its id.
func (r *Repository) Create(name, kind, urlEncrypted, hint, events string, now time.Time) (string, error) {
	var id string
	err := r.db.QueryRow(
		`INSERT INTO notification_channels (id, name, kind, url_encrypted, url_hint, events, enabled, created_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, ?, 1, ?)
		 RETURNING id`,
		name, kind, urlEncrypted, hint, events, now.Unix(),
	).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("notification: create: %w", err)
	}
	return id, nil
}

// List returns channels oldest first.
func (r *Repository) List() ([]Channel, error) {
	rows, err := r.db.Query(`SELECT ` + kolom + ` FROM notification_channels ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("notification: list: %w", err)
	}
	defer rows.Close()

	out := []Channel{}
	for rows.Next() {
		c, _, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// Find returns one channel including its encrypted URL.
func (r *Repository) Find(id string) (*Channel, string, error) {
	row := r.db.QueryRow(`SELECT `+kolom+` FROM notification_channels WHERE id = ?`, id)
	c, url, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	return c, url, err
}

// EnabledFor returns the channels subscribed to an event.
func (r *Repository) EnabledFor(event string) ([]Channel, map[string]string, error) {
	rows, err := r.db.Query(`SELECT ` + kolom + ` FROM notification_channels WHERE enabled = 1`)
	if err != nil {
		return nil, nil, fmt.Errorf("notification: enabled: %w", err)
	}
	defer rows.Close()

	var out []Channel
	urls := map[string]string{}
	for rows.Next() {
		c, url, err := scan(rows)
		if err != nil {
			return nil, nil, err
		}
		if !berlangganan(c.Events, event) {
			continue
		}
		out = append(out, *c)
		urls[c.ID] = url
	}
	return out, urls, rows.Err()
}

// SetEnabled turns a channel on or off.
func (r *Repository) SetEnabled(id string, enabled bool) error {
	var flag int
	if enabled {
		flag = 1
	}
	res, err := r.db.Exec(`UPDATE notification_channels SET enabled = ? WHERE id = ?`, flag, id)
	if err != nil {
		return fmt.Errorf("notification: set enabled: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a channel.
func (r *Repository) Delete(id string) error {
	res, err := r.db.Exec(`DELETE FROM notification_channels WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("notification: delete: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchDelivery records the last delivery outcome.
func (r *Repository) TouchDelivery(id, status string, now time.Time) error {
	_, err := r.db.Exec(
		`UPDATE notification_channels SET last_status = ?, last_sent_at = ? WHERE id = ?`,
		status, now.Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("notification: touch: %w", err)
	}
	return nil
}

func berlangganan(events []string, target string) bool {
	for _, e := range events {
		if e == target {
			return true
		}
	}
	return false
}

type scanner interface {
	Scan(dest ...any) error
}

func scan(row scanner) (*Channel, string, error) {
	c := &Channel{}
	var url, events string
	var enabled int
	var lastStatus sql.NullString
	var lastSent sql.NullInt64
	var created int64
	if err := row.Scan(&c.ID, &c.Name, &c.Kind, &url, &c.Hint, &events, &enabled,
		&lastStatus, &lastSent, &created); err != nil {
		return nil, "", err
	}
	c.Events = pecahEvents(events)
	c.Enabled = enabled == 1
	c.LastStatus = lastStatus.String
	c.CreatedAt = time.Unix(created, 0).UTC()
	if lastSent.Valid {
		t := time.Unix(lastSent.Int64, 0).UTC()
		c.LastSentAt = &t
	}
	return c, url, nil
}

func pecahEvents(raw string) []string {
	out := []string{}
	for _, e := range strings.Split(raw, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}
