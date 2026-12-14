package domains

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"

	"github.com/razad/razad/internal/audit"
)

var (
	ErrNotFound      = errors.New("domain: not found")
	ErrInvalidName   = errors.New("domain: invalid DNS name")
	ErrAlreadyExists = errors.New("domain: name already registered")
)

// hostnameRegex matches a basic DNS name (no scheme, no path). It is not a
// full RFC 1035 implementation but is sufficient for validation.
var hostnameRegex = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// Service handles domain-related business logic.
type Service struct {
	repo      *Repository
	audit     *audit.Service
	apps      AppChecker
	lookupTXT func(name string) ([]string, error)
}

// AppChecker reports whether an application belongs to an organization.
type AppChecker interface {
	AppInOrg(orgID, appID string) (bool, error)
}

// SetAppChecker wires app ownership checks for bindings.
func (s *Service) SetAppChecker(a AppChecker) { s.apps = a }

// NewService creates a domain service.
func NewService(repo *Repository) *Service {
	return &Service{repo: repo, lookupTXT: net.LookupTXT}
}

// SetTXTLookup replaces DNS TXT lookup in tests.
func (s *Service) SetTXTLookup(fn func(name string) ([]string, error)) { s.lookupTXT = fn }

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

// ValidateName returns nil if the name is a valid DNS name.
func ValidateName(name string) error {
	if name == "" {
		return ErrInvalidName
	}
	if !hostnameRegex.MatchString(name) {
		return ErrInvalidName
	}
	return nil
}

// Create registers a new domain.
func (s *Service) Create(ctx context.Context, userID, orgID, name string, targetPort int, tlsEnabled bool) (*Domain, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	if existing, err := s.repo.FindByName(name); err == nil && existing != nil {
		return nil, ErrAlreadyExists
	}
	d, err := s.repo.Create(orgID, name, targetPort, tlsEnabled)
	if err != nil {
		return nil, fmt.Errorf("domain: create: %w", err)
	}
	s.record(ctx, userID, "domain.create", "domain", d.ID, map[string]any{
		"name": d.Name, "target_port": d.TargetPort, "tls_enabled": d.TLSEnabled,
	})
	return d, nil
}

// Get retrieves a domain by ID for the given user (must be in the same org).
func (s *Service) Get(userID, orgID, id string) (*Domain, error) {
	if orgID == "" {
		return nil, ErrNotFound
	}
	d, err := s.repo.FindByIDForOrg(orgID, id)
	if err != nil {
		return nil, ErrNotFound
	}
	return d, nil
}

// GetWithBindings returns a domain plus all its bindings.
func (s *Service) GetWithBindings(userID, orgID, id string) (*DomainWithBindings, error) {
	d, err := s.Get(userID, orgID, id)
	if err != nil {
		return nil, err
	}
	bindings, err := s.repo.ListBindings(d.ID)
	if err != nil {
		return nil, err
	}
	if bindings == nil {
		bindings = []Binding{}
	}
	return &DomainWithBindings{Domain: *d, Bindings: bindings}, nil
}

// List returns all domains in an organization.
func (s *Service) List(userID, orgID string) ([]Domain, error) {
	out, err := s.repo.ListForOrg(orgID)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return []Domain{}, nil
	}
	return out, nil
}

// Update modifies mutable fields.
func (s *Service) Update(ctx context.Context, userID, orgID, id string, targetPort *int, tlsEnabled *bool) (*Domain, error) {
	if _, err := s.Get(userID, orgID, id); err != nil {
		return nil, err
	}
	d, err := s.repo.Update(id, targetPort, tlsEnabled)
	if err != nil {
		return nil, err
	}
	s.record(ctx, userID, "domain.update", "domain", id, map[string]any{
		"target_port": d.TargetPort, "tls_enabled": d.TLSEnabled,
	})
	return d, nil
}

// Delete removes a domain and all its bindings.
func (s *Service) Delete(ctx context.Context, userID, orgID, id string) error {
	if _, err := s.Get(userID, orgID, id); err != nil {
		return err
	}
	if err := s.repo.Delete(id); err != nil {
		return fmt.Errorf("domain: delete: %w", err)
	}
	s.record(ctx, userID, "domain.delete", "domain", id, nil)
	return nil
}

// Bind attaches a domain to an app on a specific port.
func (s *Service) Bind(ctx context.Context, userID, orgID, domainID, appID string, port int, pathPrefix string) (*Binding, error) {
	if _, err := s.Get(userID, orgID, domainID); err != nil {
		return nil, err
	}
	if s.apps != nil {
		ok, err := s.apps.AppInOrg(orgID, appID)
		if err != nil || !ok {
			return nil, ErrNotFound
		}
	}
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("domain: invalid port")
	}
	if pathPrefix == "" {
		pathPrefix = "/"
	}
	b, err := s.repo.CreateBinding(domainID, appID, port, pathPrefix)
	if err != nil {
		return nil, err
	}
	s.record(ctx, userID, "domain.bind", "domain", domainID, map[string]any{
		"app_id": appID, "port": port, "path_prefix": pathPrefix,
	})
	return b, nil
}

// Unbind removes a binding.
func (s *Service) Unbind(ctx context.Context, userID, orgID, domainID, appID string) error {
	if _, err := s.Get(userID, orgID, domainID); err != nil {
		return err
	}
	if s.apps != nil {
		ok, err := s.apps.AppInOrg(orgID, appID)
		if err != nil || !ok {
			return ErrNotFound
		}
	}
	if err := s.repo.DeleteBinding(domainID, appID); err != nil {
		return err
	}
	s.record(ctx, userID, "domain.unbind", "domain", domainID, map[string]any{"app_id": appID})
	return nil
}

// Verify checks the _razad.<domain> TXT record and activates the domain.
func (s *Service) Verify(ctx context.Context, userID, orgID, id string) (*Domain, error) {
	d, err := s.Get(userID, orgID, id)
	if err != nil {
		return nil, err
	}
	if s.lookupTXT == nil {
		s.lookupTXT = net.LookupTXT
	}
	txts, err := s.lookupTXT("_razad." + d.Name)
	if err != nil {
		return nil, fmt.Errorf("domain: TXT lookup failed: %w", err)
	}
	for _, value := range txts {
		if strings.TrimSpace(value) == d.VerificationToken && d.VerificationToken != "" {
			if err := s.repo.SetStatus(d.ID, "active"); err != nil {
				return nil, err
			}
			d.Status = "active"
			s.record(ctx, userID, "domain.verify", "domain", d.ID, map[string]any{"name": d.Name})
			return d, nil
		}
	}
	return nil, fmt.Errorf("domain: TXT record does not match")
}

// DomainVerified reports whether a domain belongs to org and is active.
func (s *Service) DomainVerified(orgID, name string) (bool, error) {
	d, err := s.repo.FindByName(name)
	if err != nil {
		return false, err
	}
	return d.OrganizationID == orgID && d.Status == "active", nil
}

// SetStatus updates a domain's lifecycle status.
func (s *Service) SetStatus(id, status string) error {
	return s.repo.SetStatus(id, status)
}

// MarkActive is a convenience for SSL-issuance callers.
func (s *Service) MarkActive(id string) error {
	return s.SetStatus(id, "active")
}
