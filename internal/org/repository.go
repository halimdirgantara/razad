package org

import (
	"database/sql"
	"fmt"
)

// Repository handles org-related database operations.
type Repository struct {
	db *sql.DB
}

// NewRepository creates an org repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const orgColumns = `id, name, slug, owner_user_id, created_at, updated_at`

// Create inserts a new organization.
func (r *Repository) Create(name, slug, ownerUserID string) (*Organization, error) {
	org := &Organization{}

	err := r.db.QueryRow(
		`INSERT INTO organizations (id, name, slug, owner_user_id, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, datetime('now'), datetime('now'))
		 RETURNING `+orgColumns,
		name, slug, ownerUserID,
	).Scan(&org.ID, &org.Name, &org.Slug, &org.OwnerUserID, &org.CreatedAt, &org.UpdatedAt)

	if err != nil {
		return nil, fmt.Errorf("org: create: %w", err)
	}

	return org, nil
}

// FindByID retrieves an organization by ID.
func (r *Repository) FindByID(id string) (*Organization, error) {
	org := &Organization{}

	err := r.db.QueryRow(
		`SELECT `+orgColumns+` FROM organizations WHERE id = ?`, id,
	).Scan(&org.ID, &org.Name, &org.Slug, &org.OwnerUserID, &org.CreatedAt, &org.UpdatedAt)

	if err != nil {
		return nil, fmt.Errorf("org: find by id: %w", err)
	}

	return org, nil
}

// FindBySlug retrieves an organization by slug.
func (r *Repository) FindBySlug(slug string) (*Organization, error) {
	org := &Organization{}

	err := r.db.QueryRow(
		`SELECT `+orgColumns+` FROM organizations WHERE slug = ?`, slug,
	).Scan(&org.ID, &org.Name, &org.Slug, &org.OwnerUserID, &org.CreatedAt, &org.UpdatedAt)

	if err != nil {
		return nil, fmt.Errorf("org: find by slug: %w", err)
	}

	return org, nil
}

// List returns all organizations for the given user.
func (r *Repository) List(userID string) ([]Organization, error) {
	rows, err := r.db.Query(
		`SELECT o.id, o.name, o.slug, o.owner_user_id, o.created_at, o.updated_at
		 FROM organizations o
		 JOIN organization_members om ON om.organization_id = o.id
		 WHERE om.user_id = ?
		 ORDER BY o.name`, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("org: list: %w", err)
	}
	defer rows.Close()

	var orgs []Organization
	for rows.Next() {
		var org Organization
		if err := rows.Scan(&org.ID, &org.Name, &org.Slug, &org.OwnerUserID, &org.CreatedAt, &org.UpdatedAt); err != nil {
			return nil, fmt.Errorf("org: list scan: %w", err)
		}
		orgs = append(orgs, org)
	}

	return orgs, nil
}

// Membership is an organization together with the caller's role in it.
type Membership struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Role        string `json:"role"`
	OwnerUserID string `json:"owner_user_id"`
}

// ListMemberships returns the organizations of a user with their role, which
// List does not carry.
func (r *Repository) ListMemberships(userID string) ([]Membership, error) {
	rows, err := r.db.Query(
		`SELECT o.id, o.name, o.slug, om.role, o.owner_user_id
		 FROM organizations o
		 JOIN organization_members om ON om.organization_id = o.id
		 WHERE om.user_id = ?
		 ORDER BY o.name`, userID)
	if err != nil {
		return nil, fmt.Errorf("org: list memberships: %w", err)
	}
	defer rows.Close()

	hasil := make([]Membership, 0, 2)
	for rows.Next() {
		var m Membership
		if err := rows.Scan(&m.ID, &m.Name, &m.Slug, &m.Role, &m.OwnerUserID); err != nil {
			return nil, fmt.Errorf("org: scan membership: %w", err)
		}
		hasil = append(hasil, m)
	}
	return hasil, rows.Err()
}

// Delete removes an organization by ID.
func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM organizations WHERE id = ?`, id)
	return err
}

// AddMember adds a user to an organization with the given role.
func (r *Repository) AddMember(orgID, userID, role string) (*Member, error) {
	member := &Member{}

	err := r.db.QueryRow(
		`INSERT INTO organization_members (id, organization_id, user_id, role, created_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, datetime('now'))
		 RETURNING id, organization_id, user_id, role, created_at`,
		orgID, userID, role,
	).Scan(&member.ID, &member.OrganizationID, &member.UserID, &member.Role, &member.CreatedAt)

	if err != nil {
		return nil, fmt.Errorf("org: add member: %w", err)
	}

	return member, nil
}

// RemoveMember removes a user from an organization.
func (r *Repository) RemoveMember(orgID, userID string) error {
	_, err := r.db.Exec(
		`DELETE FROM organization_members WHERE organization_id = ? AND user_id = ?`,
		orgID, userID,
	)
	return err
}

// IsMember checks if a user is a member of the organization.
func (r *Repository) IsMember(orgID, userID string) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM organization_members WHERE organization_id = ? AND user_id = ?`,
		orgID, userID,
	).Scan(&count)

	return count > 0, err
}

// ListMembers returns every member of an organization with their identity.
func (r *Repository) ListMembers(orgID string) ([]MemberDetail, error) {
	rows, err := r.db.Query(
		`SELECT m.id, m.organization_id, m.user_id, m.role, m.created_at, u.name, u.email
		 FROM organization_members m
		 JOIN users u ON u.id = m.user_id
		 WHERE m.organization_id = ?
		 ORDER BY m.created_at ASC, m.rowid ASC`,
		orgID,
	)
	if err != nil {
		return nil, fmt.Errorf("org: list members: %w", err)
	}
	defer rows.Close()

	out := []MemberDetail{}
	for rows.Next() {
		var m MemberDetail
		if err := rows.Scan(&m.ID, &m.OrganizationID, &m.UserID, &m.Role, &m.CreatedAt, &m.Name, &m.Email); err != nil {
			return nil, fmt.Errorf("org: scan member: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// FindMember returns a single membership, or ErrNotFound.
func (r *Repository) FindMember(orgID, userID string) (*Member, error) {
	m := &Member{}
	err := r.db.QueryRow(
		`SELECT id, organization_id, user_id, role, created_at
		 FROM organization_members WHERE organization_id = ? AND user_id = ?`,
		orgID, userID,
	).Scan(&m.ID, &m.OrganizationID, &m.UserID, &m.Role, &m.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("org: find member: %w", err)
	}
	return m, nil
}

// UpdateMemberRole changes a member's role.
func (r *Repository) UpdateMemberRole(orgID, userID, role string) error {
	res, err := r.db.Exec(
		`UPDATE organization_members SET role = ? WHERE organization_id = ? AND user_id = ?`,
		role, orgID, userID,
	)
	if err != nil {
		return fmt.Errorf("org: update member role: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountAdmins returns how many admins an organization has.
func (r *Repository) CountAdmins(orgID string) (int, error) {
	var n int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM organization_members WHERE organization_id = ? AND role = 'admin'`,
		orgID,
	).Scan(&n)
	return n, err
}

// FindUserByEmail resolves an existing account, which is how a member is added
// without an invitation flow.
func (r *Repository) FindUserByEmail(email string) (id, name string, err error) {
	err = r.db.QueryRow(
		`SELECT id, name FROM users WHERE lower(email) = lower(?)`, email,
	).Scan(&id, &name)
	if err == sql.ErrNoRows {
		return "", "", ErrUserNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("org: find user: %w", err)
	}
	return id, name, nil
}
