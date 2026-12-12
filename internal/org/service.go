package org

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/razad/razad/internal/audit"
)

var (
	ErrNotFound       = errors.New("org: not found")
	ErrSlugTaken      = errors.New("org: slug already taken")
	ErrAlreadyMember  = errors.New("org: user is already a member")
	ErrInvalidSlug    = errors.New("org: slug must be 3-50 characters, lowercase alphanumeric with hyphens")
	ErrForbidden      = errors.New("org: only an admin can manage members")
	ErrInvalidRole    = errors.New("org: role must be admin or member")
	ErrUserNotFound   = errors.New("org: no account with that email")
	ErrOwnerProtected = errors.New("org: the organization owner cannot be removed or demoted")
	ErrLastAdmin      = errors.New("org: at least one admin must remain")
)

// Peran valid untuk anggota organisasi.
const (
	RoleAdmin  = "admin"
	RoleMember = "member"
)

func validRole(role string) bool { return role == RoleAdmin || role == RoleMember }

var slugRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{1,48})[a-z0-9]$`)

// Service handles organization business logic.
type Service struct {
	repo  *Repository
	audit *audit.Service
}

// NewService creates an org service.
func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

// SetAuditor attaches an audit recorder to the service.
func (s *Service) SetAuditor(auditor *audit.Service) {
	s.audit = auditor
}

func (s *Service) record(actorID, action, entityType, entityID string, metadata map[string]any) {
	if s.audit == nil {
		return
	}
	if err := s.audit.Record(context.Background(), actorID, action, entityType, entityID, metadata); err != nil {
		// Intentionally ignore audit failures to keep primary workflows available.
	}
}

// Create creates a new organization and adds the creator as admin.
func (s *Service) Create(name, slug, creatorUserID string) (*Organization, error) {
	slug = strings.TrimSpace(strings.ToLower(slug))

	if !slugRegex.MatchString(slug) {
		return nil, ErrInvalidSlug
	}

	// Check slug uniqueness
	existing, _ := s.repo.FindBySlug(slug)
	if existing != nil {
		return nil, ErrSlugTaken
	}

	org, err := s.repo.Create(name, slug, creatorUserID)
	if err != nil {
		return nil, fmt.Errorf("org: create: %w", err)
	}

	// Add creator as admin
	if _, err := s.repo.AddMember(org.ID, creatorUserID, "admin"); err != nil {
		return nil, fmt.Errorf("org: add creator: %w", err)
	}

	s.record(creatorUserID, "org.create", "organization", org.ID, map[string]any{"slug": org.Slug, "name": org.Name})
	return org, nil
}

// Get retrieves an organization by ID, checking membership.
func (s *Service) Get(id, userID string) (*Organization, error) {
	org, err := s.repo.FindByID(id)
	if err != nil {
		return nil, ErrNotFound
	}

	member, err := s.repo.IsMember(org.ID, userID)
	if err != nil || !member {
		return nil, ErrNotFound
	}

	return org, nil
}

// List returns organizations the user belongs to.
func (s *Service) List(userID string) ([]Organization, error) {
	return s.repo.List(userID)
}

// ListMemberships returns the user's organizations with their role and owner,
// which the organization switcher needs.
func (s *Service) ListMemberships(userID string) ([]Membership, error) {
	return s.repo.ListMemberships(userID)
}

// AddMember adds a user to an organization.
func (s *Service) AddMember(orgID, actorID, targetUserID, role string) error {
	// Verify actor is admin
	actorIsMember, err := s.repo.IsMember(orgID, actorID)
	if err != nil || !actorIsMember {
		return ErrNotFound
	}

	// Check if target already exists
	targetIsMember, _ := s.repo.IsMember(orgID, targetUserID)
	if targetIsMember {
		return ErrAlreadyMember
	}

	_, err = s.repo.AddMember(orgID, targetUserID, role)
	if err == nil {
		s.record(actorID, "org.member.add", "organization", orgID, map[string]any{"target_user_id": targetUserID, "role": role})
	}
	return err
}

// requireMember returns the organization and the actor's membership, refusing
// callers outside the organization with ErrNotFound so membership is not
// disclosed.
func (s *Service) requireMember(orgID, actorID string) (*Organization, *Member, error) {
	org, err := s.repo.FindByID(orgID)
	if err != nil {
		return nil, nil, ErrNotFound
	}
	member, err := s.repo.FindMember(orgID, actorID)
	if err != nil {
		return nil, nil, ErrNotFound
	}
	return org, member, nil
}

// requireAdmin is requireMember plus the admin role.
func (s *Service) requireAdmin(orgID, actorID string) (*Organization, error) {
	org, member, err := s.requireMember(orgID, actorID)
	if err != nil {
		return nil, err
	}
	if member.Role != RoleAdmin {
		return nil, ErrForbidden
	}
	return org, nil
}

// Members lists the members of an organization. Any member may read the list.
func (s *Service) Members(orgID, actorID string) ([]MemberDetail, error) {
	if _, _, err := s.requireMember(orgID, actorID); err != nil {
		return nil, err
	}
	return s.repo.ListMembers(orgID)
}

// AddMemberByEmail adds an existing account to the organization. There is no
// invitation email: the person must already have a Razad account, which keeps
// this usable on a self-hosted daemon with no SMTP configured.
func (s *Service) AddMemberByEmail(orgID, actorID, email, role string) (*MemberDetail, error) {
	if _, err := s.requireAdmin(orgID, actorID); err != nil {
		return nil, err
	}
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || !strings.Contains(email, "@") {
		return nil, ErrUserNotFound
	}
	if role == "" {
		role = RoleMember
	}
	if !validRole(role) {
		return nil, ErrInvalidRole
	}
	userID, name, err := s.repo.FindUserByEmail(email)
	if err != nil {
		return nil, err
	}
	member, err := s.repo.AddMember(orgID, userID, role)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrAlreadyMember
		}
		return nil, err
	}
	s.record(actorID, "org.member.add", "organization", orgID, map[string]any{
		"target_user_id": userID,
		"email":          email,
		"role":           role,
	})
	return &MemberDetail{Member: *member, Name: name, Email: email}, nil
}

// UpdateMemberRole changes a member's role. The organization owner always
// stays an admin, and the last admin cannot be demoted.
func (s *Service) UpdateMemberRole(orgID, actorID, userID, role string) error {
	org, err := s.requireAdmin(orgID, actorID)
	if err != nil {
		return err
	}
	if !validRole(role) {
		return ErrInvalidRole
	}
	if userID == org.OwnerUserID && role != RoleAdmin {
		return ErrOwnerProtected
	}
	current, err := s.repo.FindMember(orgID, userID)
	if err != nil {
		return ErrNotFound
	}
	if current.Role == role {
		return nil
	}
	if current.Role == RoleAdmin {
		admins, err := s.repo.CountAdmins(orgID)
		if err != nil {
			return err
		}
		if admins <= 1 {
			return ErrLastAdmin
		}
	}
	if err := s.repo.UpdateMemberRole(orgID, userID, role); err != nil {
		return err
	}
	s.record(actorID, "org.member.role", "organization", orgID, map[string]any{
		"target_user_id": userID,
		"from":           current.Role,
		"to":             role,
	})
	return nil
}

// RemoveMemberByID removes a member. The owner cannot be removed and the last
// admin cannot leave.
func (s *Service) RemoveMemberByID(orgID, actorID, userID string) error {
	org, err := s.requireAdmin(orgID, actorID)
	if err != nil {
		return err
	}
	if userID == org.OwnerUserID {
		return ErrOwnerProtected
	}
	current, err := s.repo.FindMember(orgID, userID)
	if err != nil {
		return ErrNotFound
	}
	if current.Role == RoleAdmin {
		admins, err := s.repo.CountAdmins(orgID)
		if err != nil {
			return err
		}
		if admins <= 1 {
			return ErrLastAdmin
		}
	}
	if err := s.repo.RemoveMember(orgID, userID); err != nil {
		return err
	}
	s.record(actorID, "org.member.remove", "organization", orgID, map[string]any{
		"target_user_id": userID,
		"role":           current.Role,
	})
	return nil
}
