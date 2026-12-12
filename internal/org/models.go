package org

import "time"

// Organization represents the top-level tenant boundary.
type Organization struct {
	ID          string    `json:"id" db:"id"`
	Name        string    `json:"name" db:"name"`
	Slug        string    `json:"slug" db:"slug"`
	OwnerUserID string    `json:"owner_user_id" db:"owner_user_id"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time `json:"updated_at" db:"updated_at"`
}

// Member represents a user's membership in an organization.
type Member struct {
	ID             string    `json:"id" db:"id"`
	OrganizationID string    `json:"organization_id" db:"organization_id"`
	UserID         string    `json:"user_id" db:"user_id"`
	Role           string    `json:"role" db:"role"`
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
}

// MemberDetail is a membership joined with the user it belongs to, which is
// what the panel needs to render a member list.
type MemberDetail struct {
	Member
	Name  string `json:"name" db:"name"`
	Email string `json:"email" db:"email"`
}
