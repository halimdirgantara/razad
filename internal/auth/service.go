// Package auth provides authentication, session management, and API token
// validation for the Razad daemon.
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Common auth errors.
var (
	ErrInvalidCredentials = errors.New("auth: invalid email or password")
	ErrSessionExpired     = errors.New("auth: session expired")
	ErrSessionNotFound    = errors.New("auth: session not found")
	ErrEmailTaken         = errors.New("auth: email already registered")
	ErrAccountPending     = errors.New("auth: account pending approval")
	ErrAccountInactive    = errors.New("auth: account is not active")
	ErrWeakPassword       = errors.New("auth: password too weak (minimum 8 characters)")
	ErrWrongPassword      = errors.New("auth: current password is wrong")
	ErrEmptyName          = errors.New("auth: name must not be empty")
	ErrCurrentSession     = errors.New("auth: refuse to revoke the session that made the request")
)

// Service handles authentication business logic.
type Service struct {
	repo       *Repository
	sessionTTL time.Duration
}

// NewService creates an auth service with the given repository and config.
func NewService(repo *Repository, sessionTTLMinutes int) *Service {
	ttl := time.Duration(sessionTTLMinutes) * time.Minute
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Service{repo: repo, sessionTTL: ttl}
}

// Register creates a new user account.
func (s *Service) Register(name, email, password string) (*UserInfo, error) {
	return s.RegisterWithStatus(name, email, password, "active")
}

// RegisterWithStatus creates an active or pending account.
func (s *Service) RegisterWithStatus(name, email, password, status string) (*UserInfo, error) {
	if len(password) < 8 {
		return nil, ErrWeakPassword
	}

	// Check for existing user
	existing, _ := s.repo.FindByEmail(email)
	if existing != nil {
		return nil, ErrEmailTaken
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("auth: failed to hash password: %w", err)
	}

	user, err := s.repo.CreateUserWithStatus(name, email, string(hash), status)
	if err != nil {
		return nil, fmt.Errorf("auth: failed to create user: %w", err)
	}

	return &UserInfo{ID: user.ID, Name: user.Name, Email: user.Email, IsOperator: user.IsOperator}, nil
}

// Login validates credentials and creates a session. client records where the
// session was opened so Settings can list and revoke it later.
func (s *Service) Login(email, password string, client ClientInfo) (*LoginResponse, error) {
	user, err := s.repo.FindByEmail(email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}
	if user.Status == "pending" {
		return nil, ErrAccountPending
	}
	if user.Status != "active" {
		return nil, ErrAccountInactive
	}

	token, err := generateToken(32)
	if err != nil {
		return nil, fmt.Errorf("auth: failed to generate token: %w", err)
	}

	session, err := s.repo.CreateSession(user.ID, token, time.Now().Add(s.sessionTTL), client)
	if err != nil {
		return nil, fmt.Errorf("auth: failed to create session: %w", err)
	}

	_ = session // the raw token, not its stored digest, is what the client gets
	return &LoginResponse{
		Token: token,
		User:  UserInfo{ID: user.ID, Name: user.Name, Email: user.Email, IsOperator: user.IsOperator},
	}, nil
}

// PendingUsers lists accounts waiting for approval.
func (s *Service) PendingUsers() ([]UserInfo, error) { return s.repo.ListPendingUsers() }

// ApproveUser activates a pending account; RejectUser disables it.
func (s *Service) ApproveUser(id string) error { return s.repo.SetUserStatus(id, "active") }
func (s *Service) RejectUser(id string) error {
	if err := s.repo.SetUserStatus(id, "rejected"); err != nil {
		return err
	}
	return s.repo.DeleteAllSessions(id)
}

// ValidateSession checks if a session token is valid and not expired.
func (s *Service) ValidateSession(token string) (*UserInfo, error) {
	session, err := s.repo.FindSession(token)
	if err != nil {
		return nil, ErrSessionNotFound
	}

	if time.Now().After(session.ExpiresAt) {
		s.repo.DeleteSession(token)
		return nil, ErrSessionExpired
	}

	user, err := s.repo.FindByID(session.UserID)
	if err != nil {
		return nil, ErrSessionNotFound
	}
	if user.Status != "active" {
		return nil, ErrSessionNotFound
	}

	return &UserInfo{ID: user.ID, Name: user.Name, Email: user.Email, IsOperator: user.IsOperator}, nil
}

// UserByEmail returns the safe representation for an existing account.
func (s *Service) UserByEmail(email string) (*UserInfo, error) {
	user, err := s.repo.FindByEmail(email)
	if err != nil {
		return nil, ErrSessionNotFound
	}
	return &UserInfo{ID: user.ID, Name: user.Name, Email: user.Email, IsOperator: user.IsOperator}, nil
}

// ResetPassword sets a new password without the current one. Only the
// bootstrap path uses it, to rotate a known default on upgrade, and it signs
// out every existing session.
func (s *Service) ResetPassword(userID, next string) error {
	if len(next) < 8 {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("auth: hash password: %w", err)
	}
	if err := s.repo.UpdatePassword(userID, string(hash)); err != nil {
		return err
	}
	return s.repo.DeleteAllSessions(userID)
}

// BootstrapPasswordIsDefault reports whether the account still uses the
// historical fixed password, so an upgrade can rotate it.
func (s *Service) BootstrapPasswordIsDefault(email string) bool {
	user, err := s.repo.FindByEmail(email)
	if err != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte("razadadmin")) == nil
}

// SetOperator grants or revokes daemon-operator authority.
func (s *Service) SetOperator(userID string, operator bool) error {
	return s.repo.SetOperator(userID, operator)
}

// Logout invalidates a session.
func (s *Service) Logout(token string) error {
	return s.repo.DeleteSession(token)
}

// UserByID returns the safe user representation, without the password hash.
func (s *Service) UserByID(userID string) (*UserInfo, error) {
	user, err := s.repo.FindByID(userID)
	if err != nil {
		return nil, ErrSessionNotFound
	}
	return &UserInfo{ID: user.ID, Name: user.Name, Email: user.Email, IsOperator: user.IsOperator}, nil
}

// UpdateProfile changes the display name. Email is deliberately not editable
// here: it is the login identifier, and changing it would need re-verification.
func (s *Service) UpdateProfile(userID, name string) (*UserInfo, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrEmptyName
	}
	if len(name) > 80 {
		return nil, ErrEmptyName
	}
	if err := s.repo.UpdateName(userID, name); err != nil {
		return nil, err
	}
	user, err := s.repo.FindByID(userID)
	if err != nil {
		return nil, fmt.Errorf("auth: reload user: %w", err)
	}
	return &UserInfo{ID: user.ID, Name: user.Name, Email: user.Email, IsOperator: user.IsOperator}, nil
}

// ChangePassword verifies the current password, stores the new hash, and signs
// out every other session so a stolen session cannot outlive the change. The
// session that made the request keeps working.
func (s *Service) ChangePassword(userID, current, next, currentToken string) error {
	user, err := s.repo.FindByID(userID)
	if err != nil {
		return ErrSessionNotFound
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(current)); err != nil {
		return ErrWrongPassword
	}
	if len(next) < 8 {
		return ErrWeakPassword
	}
	if current == next {
		return ErrWeakPassword
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("auth: failed to hash password: %w", err)
	}
	if err := s.repo.UpdatePassword(userID, string(hash)); err != nil {
		return err
	}
	if _, err := s.repo.DeleteOtherSessions(userID, currentToken); err != nil {
		return err
	}
	return nil
}

// Sessions lists the user's live sessions and marks the caller's own.
func (s *Service) Sessions(userID, currentToken string) ([]SessionInfo, error) {
	sessions, err := s.repo.ListSessions(userID)
	if err != nil {
		return nil, err
	}
	hasil := make([]SessionInfo, 0, len(sessions))
	for _, sesi := range sessions {
		hasil = append(hasil, SessionInfo{
			ID:        sesi.ID,
			CreatedAt: sesi.CreatedAt,
			ExpiresAt: sesi.ExpiresAt,
			IP:        sesi.IP,
			UserAgent: sesi.UserAgent,
			Current:   sesi.Token == hashToken(currentToken),
		})
	}
	return hasil, nil
}

// RevokeSession signs out one session of the user. The current session is
// refused: use logout, which also clears the panel's token.
func (s *Service) RevokeSession(userID, sessionID, currentToken string) error {
	sessions, err := s.repo.ListSessions(userID)
	if err != nil {
		return err
	}
	for _, sesi := range sessions {
		if sesi.ID != sessionID {
			continue
		}
		if sesi.Token == hashToken(currentToken) {
			return ErrCurrentSession
		}
		dihapus, err := s.repo.DeleteSessionByID(userID, sessionID)
		if err != nil {
			return err
		}
		if dihapus == 0 {
			return ErrSessionNotFound
		}
		return nil
	}
	return ErrSessionNotFound
}

// RevokeOtherSessions signs out everything except the caller's session.
func (s *Service) RevokeOtherSessions(userID, currentToken string) (int64, error) {
	return s.repo.DeleteOtherSessions(userID, currentToken)
}

// generateToken generates a cryptographically random hex token.
func generateToken(length int) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}
