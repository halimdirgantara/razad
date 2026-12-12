package projects

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/razad/razad/internal/audit"
	"github.com/razad/razad/internal/org"
)

var (
	ErrNotFound      = errors.New("project: not found")
	ErrInvalidName   = errors.New("project: name is required")
	ErrInvalidSlug   = errors.New("project: slug must be 2-50 characters, lowercase alphanumeric with hyphens")
	ErrAlreadyExists = errors.New("project: slug already used in this organization")
	ErrAccessDenied  = errors.New("project: access denied")
	ErrNotEmpty      = errors.New("project: still has apps; move or delete them first")
)

var slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,48})[a-z0-9]$`)

// Service handles project business logic.
type Service struct {
	repo  *Repository
	audit *audit.Service
}

// NewService creates a projects service.
func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

// SetAuditor attaches an audit recorder.
func (s *Service) SetAuditor(auditor *audit.Service) {
	s.audit = auditor
}

func (s *Service) record(ctx context.Context, actorID, action, entityType, entityID string, metadata map[string]any) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Record(ctx, actorID, action, entityType, entityID, metadata)
}

// authorize checks the user is a member of the project's org.
func (s *Service) authorize(userID, projectID string) error {
	ok, err := s.repo.IsMember(projectID, userID)
	if err != nil {
		return fmt.Errorf("project: authorize: %w", err)
	}
	if !ok {
		return ErrAccessDenied
	}
	return nil
}

// ValidateName returns an error if the name is invalid.
func ValidateName(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidName
	}
	return nil
}

// ValidateSlug returns an error if the slug is invalid.
func ValidateSlug(slug string) error {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if !slugRe.MatchString(slug) {
		return ErrInvalidSlug
	}
	return nil
}

// Create registers a new project in the given org.
func (s *Service) Create(ctx context.Context, userID, orgID, name, slug string) (*Project, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	if err := ValidateSlug(slug); err != nil {
		return nil, err
	}
	if existing, _ := s.repo.FindByOrgSlug(orgID, slug); existing != nil {
		return nil, ErrAlreadyExists
	}
	p, err := s.repo.Create(orgID, strings.TrimSpace(name), strings.ToLower(slug))
	if err != nil {
		return nil, fmt.Errorf("project: create: %w", err)
	}
	s.record(ctx, userID, "project.create", "project", p.ID, map[string]any{"name": p.Name, "slug": p.Slug})
	return p, nil
}

// Get retrieves a project after authorizing the caller.
func (s *Service) Get(userID, id string) (*Project, error) {
	p, err := s.repo.FindByID(id)
	if err != nil {
		return nil, ErrNotFound
	}
	if err := s.authorize(userID, id); err != nil {
		return nil, ErrAccessDenied
	}
	return p, nil
}

// EnsureWorkspace makes sure the caller has a personal organization, creating
// it on demand. Registration does not create one, and the projects page is a
// natural first stop for a new account.
func (s *Service) EnsureWorkspace(userID string) (string, error) {
	orgID, _, err := org.EnsurePersonal(s.repo.db, userID)
	if err != nil {
		return "", fmt.Errorf("project: ensure workspace: %w", err)
	}
	return orgID, nil
}

// List returns all projects in an org. The user must be a member.
func (s *Service) List(userID, orgID string) ([]Project, error) {
	if orgID == "" {
		return nil, ErrAccessDenied
	}
	out, err := s.repo.ListForOrg(orgID)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return []Project{}, nil
	}
	return out, nil
}

// Update modifies mutable fields.
func (s *Service) Update(ctx context.Context, userID, id string, name, slug *string) (*Project, error) {
	if err := s.authorize(userID, id); err != nil {
		return nil, ErrAccessDenied
	}
	current, err := s.repo.FindByID(id)
	if err != nil {
		return nil, ErrNotFound
	}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if err := ValidateName(trimmed); err != nil {
			return nil, err
		}
		name = &trimmed
	}
	if slug != nil {
		normalized := strings.ToLower(strings.TrimSpace(*slug))
		if err := ValidateSlug(normalized); err != nil {
			return nil, err
		}
		if other, _ := s.repo.FindByOrgSlug(current.OrganizationID, normalized); other != nil && other.ID != id {
			return nil, ErrAlreadyExists
		}
		slug = &normalized
	}
	p, err := s.repo.Update(id, name, slug)
	if err != nil {
		return nil, err
	}
	s.record(ctx, userID, "project.update", "project", id, map[string]any{
		"name": p.Name, "slug": p.Slug,
	})
	return p, nil
}

// Delete removes a project. A project that still holds apps is refused: the
// apps table references projects(id) without a cascade, so deleting the row
// would either fail at the database or orphan the apps.
func (s *Service) Delete(ctx context.Context, userID, id string) error {
	if err := s.authorize(userID, id); err != nil {
		return err
	}
	n, err := s.repo.CountApps(id)
	if err != nil {
		return fmt.Errorf("project: delete: %w", err)
	}
	if n > 0 {
		return ErrNotEmpty
	}
	if err := s.repo.Delete(id); err != nil {
		return fmt.Errorf("project: delete: %w", err)
	}
	s.record(ctx, userID, "project.delete", "project", id, nil)
	return nil
}
