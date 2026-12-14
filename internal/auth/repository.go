package auth

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/razad/razad/internal/domain"
)

// Repository handles auth-related database operations.
type Repository struct {
	db *sql.DB
}

// NewRepository creates an auth repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// CreateUser inserts a new user.
func (r *Repository) CreateUser(name, email, passwordHash string) (*domain.User, error) {
	return r.CreateUserWithStatus(name, email, passwordHash, "active")
}

// CreateUserWithStatus creates a user, optionally pending approval.
func (r *Repository) CreateUserWithStatus(name, email, passwordHash, status string) (*domain.User, error) {
	user := &domain.User{}

	err := r.db.QueryRow(
		`INSERT INTO users (id, name, email, password_hash, status, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, datetime('now'), datetime('now'))
		 RETURNING id, name, email, status, created_at, updated_at`,
		name, email, passwordHash, status,
	).Scan(&user.ID, &user.Name, &user.Email, &user.Status, &user.CreatedAt, &user.UpdatedAt)

	if err != nil {
		return nil, fmt.Errorf("auth: create user: %w", err)
	}

	return user, nil
}

// FindByEmail looks up a user by email.
func (r *Repository) FindByEmail(email string) (*domain.User, error) {
	user := &domain.User{}

	err := r.db.QueryRow(
		`SELECT id, name, email, password_hash, is_operator, status, created_at, updated_at
		 FROM users WHERE email = ?`, email,
	).Scan(&user.ID, &user.Name, &user.Email, &user.PasswordHash, &user.IsOperator, &user.Status, &user.CreatedAt, &user.UpdatedAt)

	if err != nil {
		return nil, fmt.Errorf("auth: find by email: %w", err)
	}

	return user, nil
}

// FindByID looks up a user by ID.
func (r *Repository) FindByID(id string) (*domain.User, error) {
	user := &domain.User{}

	err := r.db.QueryRow(
		`SELECT id, name, email, password_hash, is_operator, status, created_at, updated_at
		 FROM users WHERE id = ?`, id,
	).Scan(&user.ID, &user.Name, &user.Email, &user.PasswordHash, &user.IsOperator, &user.Status, &user.CreatedAt, &user.UpdatedAt)

	if err != nil {
		return nil, fmt.Errorf("auth: find by id: %w", err)
	}

	return user, nil
}

// ListPendingUsers returns accounts waiting for operator approval.
func (r *Repository) ListPendingUsers() ([]UserInfo, error) {
	rows, err := r.db.Query(`SELECT id, name, email, is_operator FROM users WHERE status = 'pending' ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserInfo
	for rows.Next() {
		var u UserInfo
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.IsOperator); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetUserStatus changes an account's approval state.
func (r *Repository) SetUserStatus(id, status string) error {
	res, err := r.db.Exec(`UPDATE users SET status = ?, updated_at = datetime('now') WHERE id = ?`, status, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrSessionNotFound
	}
	return nil
}

// CreateSession inserts a new session.
func (r *Repository) CreateSession(userID, token string, expiresAt time.Time, client ClientInfo) (*Session, error) {
	session := &Session{}

	err := r.db.QueryRow(
		`INSERT INTO sessions (id, user_id, token_hash, ip, user_agent, expires_at, created_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, ?, datetime('now'))
		 RETURNING id, user_id, token_hash, ip, user_agent, expires_at, created_at`,
		userID, hashToken(token), client.IP, client.UserAgent, expiresAt,
	).Scan(&session.ID, &session.UserID, &session.Token, &session.IP, &session.UserAgent, &session.ExpiresAt, &session.CreatedAt)

	if err != nil {
		return nil, fmt.Errorf("auth: create session: %w", err)
	}

	return session, nil
}

// FindSession looks up a session by token.
func (r *Repository) FindSession(token string) (*Session, error) {
	session := &Session{}

	err := r.db.QueryRow(
		`SELECT id, user_id, token_hash, ip, user_agent, expires_at, created_at
		 FROM sessions WHERE token_hash = ?`, hashToken(token),
	).Scan(&session.ID, &session.UserID, &session.Token, &session.IP, &session.UserAgent, &session.ExpiresAt, &session.CreatedAt)

	if err != nil {
		return nil, fmt.Errorf("auth: find session: %w", err)
	}

	return session, nil
}

// DeleteSession removes a session.
func (r *Repository) DeleteSession(token string) error {
	_, err := r.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// ListSessions returns the user's sessions, newest first. created_at has
// second resolution, so rowid is the tiebreaker: two logins in the same second
// must still come back in insertion order, otherwise the panel marks the wrong
// row as the current session. Expiry is filtered in
// Go: SQLite stores the offset the driver wrote, so a SQL comparison against
// datetime('now') would misjudge sessions created in another timezone.
func (r *Repository) ListSessions(userID string) ([]Session, error) {
	rows, err := r.db.Query(
		`SELECT id, user_id, token_hash, ip, user_agent, expires_at, created_at
		 FROM sessions WHERE user_id = ?
		 ORDER BY created_at DESC, rowid DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("auth: list sessions: %w", err)
	}
	defer rows.Close()

	sekarang := time.Now()
	hasil := make([]Session, 0, 4)
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.UserID, &s.Token, &s.IP, &s.UserAgent, &s.ExpiresAt, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("auth: scan session: %w", err)
		}
		if s.ExpiresAt.After(sekarang) {
			hasil = append(hasil, s)
		}
	}
	return hasil, rows.Err()
}

// DeleteSessionByID removes one session that belongs to the user.
func (r *Repository) DeleteSessionByID(userID, id string) (int64, error) {
	res, err := r.db.Exec(`DELETE FROM sessions WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return 0, fmt.Errorf("auth: delete session: %w", err)
	}
	return res.RowsAffected()
}

// DeleteOtherSessions removes every session of the user except keepToken.
func (r *Repository) DeleteOtherSessions(userID, keepToken string) (int64, error) {
	res, err := r.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, hashToken(keepToken))
	if err != nil {
		return 0, fmt.Errorf("auth: delete other sessions: %w", err)
	}
	return res.RowsAffected()
}

// UpdatePassword stores a new password hash and touches updated_at.
func (r *Repository) UpdatePassword(userID, passwordHash string) error {
	_, err := r.db.Exec(
		`UPDATE users SET password_hash = ?, updated_at = datetime('now') WHERE id = ?`,
		passwordHash, userID)
	if err != nil {
		return fmt.Errorf("auth: update password: %w", err)
	}
	return nil
}

// UpdateName changes the display name.
func (r *Repository) UpdateName(userID, name string) error {
	_, err := r.db.Exec(
		`UPDATE users SET name = ?, updated_at = datetime('now') WHERE id = ?`,
		name, userID)
	if err != nil {
		return fmt.Errorf("auth: update name: %w", err)
	}
	return nil
}

// SetOperator grants or revokes daemon-operator authority.
func (r *Repository) SetOperator(userID string, operator bool) error {
	value := 0
	if operator {
		value = 1
	}
	_, err := r.db.Exec(`UPDATE users SET is_operator = ?, updated_at = datetime('now') WHERE id = ?`, value, userID)
	return err
}

// DeleteAllSessions signs a user out everywhere.
func (r *Repository) DeleteAllSessions(userID string) error {
	_, err := r.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID)
	return err
}
