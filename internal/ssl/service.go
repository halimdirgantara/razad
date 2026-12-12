// Package ssl provides SSL certificate issuance, renewal, and tracking
// through a real certbot integration backed by a database record per
// certificate.
package ssl

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/razad/razad/internal/audit"
)

var (
	ErrNotFound    = errors.New("ssl: certificate not found")
	ErrForbidden   = errors.New("ssl: only an organization admin can delete certificates")
	ErrInProgress  = errors.New("ssl: certificate is being issued or renewed")
	ErrOrgRequired = errors.New("ssl: an active organization is required")
)

// Request describes a cert issuance/renewal request.
type Request struct {
	Domain   string `json:"domain"`
	Email    string `json:"email"`
	Webroot  string `json:"webroot"`
	DomainID string `json:"domain_id,omitempty"`
	Staging  bool   `json:"staging,omitempty"`
}

// Certificate is the on-disk representation of an SSL certificate.
type Certificate struct {
	ID             string     `json:"id"`
	OrganizationID string     `json:"organization_id,omitempty"`
	DomainID       string     `json:"domain_id"`
	Issuer         string     `json:"issuer"`
	Status         string     `json:"status"` // pending, issuing, issued, renewing, failed, expired
	CommonName     string     `json:"common_name"`
	Serial         string     `json:"serial,omitempty"`
	IssuedAt       *time.Time `json:"issued_at,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	RenewedAt      *time.Time `json:"renewed_at,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Issuer abstracts certbot execution so tests can inject a fake. The
// default Issuer shells out to /usr/bin/certbot.
type Issuer interface {
	Issue(ctx context.Context, req Request) (*Certificate, error)
	Renew(ctx context.Context, domain string) (*Certificate, error)
}

// Service provides certbot-backed certificate issuance and renewal.
type Service struct {
	baseDir string
	repo    *Repository
	audit   *audit.Service
	issuer  Issuer
}

// NewService creates an SSL service rooted at baseDir.
func NewService(baseDir string) *Service {
	return &Service{baseDir: baseDir, issuer: NewCertbotIssuer(baseDir)}
}

// SetRepository attaches the certificate persistence layer.
func (s *Service) SetRepository(repo *Repository) {
	s.repo = repo
}

// SetAuditor attaches an audit recorder.
func (s *Service) SetAuditor(auditor *audit.Service) {
	s.audit = auditor
}

// SetIssuer overrides the default certbot issuer. Used in tests.
func (s *Service) SetIssuer(issuer Issuer) {
	s.issuer = issuer
}

func (s *Service) record(ctx context.Context, actorID, action, entityType, entityID string, metadata map[string]any) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Record(ctx, actorID, action, entityType, entityID, metadata)
}

// ValidateRequest checks whether the request is suitable for certbot.
func (s *Service) ValidateRequest(req Request) error {
	if err := validateDomain(req.Domain); err != nil {
		return fmt.Errorf("ssl: invalid domain: %w", err)
	}
	if strings.TrimSpace(req.Email) == "" || !strings.Contains(req.Email, "@") {
		return fmt.Errorf("ssl: email is required")
	}
	return nil
}

// IssueCommand renders a certbot issuance command. Exposed for callers that
// want to surface the command for inspection.
func (s *Service) IssueCommand(req Request) (string, error) {
	if err := s.ValidateRequest(req); err != nil {
		return "", err
	}
	stage := ""
	if req.Staging {
		stage = " --staging"
	}
	return fmt.Sprintf(
		"certbot certonly --webroot -w %s -d %s --email %s --agree-tos --non-interactive --keep-until-expiring%s",
		req.Webroot, req.Domain, req.Email, stage,
	), nil
}

// RenewCommand renders a certbot renewal command for a specific domain.
func (s *Service) RenewCommand(domain string) (string, error) {
	if err := validateDomain(domain); err != nil {
		return "", fmt.Errorf("ssl: invalid domain: %w", err)
	}
	return fmt.Sprintf("certbot renew --cert-name %s", domain), nil
}

// Paths returns the certificate file locations for a domain.
func (s *Service) Paths(domain string) (certPath, keyPath string, err error) {
	if err := validateDomain(domain); err != nil {
		return "", "", fmt.Errorf("ssl: invalid domain: %w", err)
	}
	live := filepath.Join(s.baseDir, "live", domain)
	return filepath.Join(live, "fullchain.pem"), filepath.Join(live, "privkey.pem"), nil
}

// Issue requests and stores a new certificate.
func (s *Service) Issue(ctx context.Context, userID, orgID string, req Request) (*Certificate, error) {
	if err := s.ValidateRequest(req); err != nil {
		return nil, err
	}
	if s.repo == nil {
		return nil, errors.New("ssl: repository not configured")
	}

	if orgID == "" {
		return nil, ErrOrgRequired
	}

	// Mark any existing row in this organization as superseded.
	existing, _ := s.repo.FindByDomainForOrg(req.Domain, orgID)
	if existing != nil {
		_ = s.repo.SetStatus(existing.ID, "superseded")
	}

	cert, err := s.issuer.Issue(ctx, req)
	if err != nil {
		s.record(ctx, userID, "ssl.issue.failed", "certificate", req.Domain, map[string]any{"error": err.Error()})
		return nil, err
	}
	cert.DomainID = req.DomainID
	cert.OrganizationID = orgID
	cert.Status = "issued"
	if existing != nil {
		cert.ID = existing.ID
		if err := s.repo.Update(cert); err != nil {
			return nil, err
		}
	} else {
		if err := s.repo.Create(cert); err != nil {
			return nil, err
		}
	}
	s.record(ctx, userID, "ssl.issue.success", "certificate", cert.ID, map[string]any{"domain": cert.CommonName})
	return cert, nil
}

// Renew renews an existing certificate.
func (s *Service) Renew(ctx context.Context, userID, orgID, domain string) (*Certificate, error) {
	if err := validateDomain(domain); err != nil {
		return nil, err
	}
	if s.repo == nil {
		return nil, errors.New("ssl: repository not configured")
	}
	if orgID == "" {
		return nil, ErrOrgRequired
	}
	admin, err := s.repo.MemberIsAdmin(orgID, userID)
	if err != nil {
		return nil, err
	}
	if !admin {
		return nil, ErrForbidden
	}
	existing, err := s.repo.FindByDomainForOrg(domain, orgID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if existing.Status == "issuing" || existing.Status == "renewing" {
		return nil, ErrInProgress
	}
	cert, err := s.issuer.Renew(ctx, domain)
	if err != nil {
		s.record(ctx, userID, "ssl.renew.failed", "certificate", domain, map[string]any{"error": err.Error()})
		return nil, err
	}
	// Update the existing row without dropping its tenant link or history.
	cert.ID = existing.ID
	cert.OrganizationID = existing.OrganizationID
	cert.DomainID = existing.DomainID
	if cert.IssuedAt == nil {
		cert.IssuedAt = existing.IssuedAt
	}
	if err := s.repo.Update(cert); err != nil {
		return nil, err
	}
	s.record(ctx, userID, "ssl.renew.success", "certificate", cert.ID, map[string]any{"domain": cert.CommonName})
	return cert, nil
}

// List returns all certificates.
func (s *Service) ListAll() ([]Certificate, error) {
	if s.repo == nil {
		return nil, errors.New("ssl: repository not configured")
	}
	return s.repo.List()
}

func (s *Service) List(orgID string) ([]Certificate, error) {
	if s.repo == nil {
		return nil, errors.New("ssl: repository not configured")
	}
	return s.repo.ListByOrg(orgID)
}

// Get returns a certificate by ID.
func (s *Service) Get(orgID, id string) (*Certificate, error) {
	if s.repo == nil {
		return nil, errors.New("ssl: repository not configured")
	}
	if orgID == "" {
		return nil, ErrOrgRequired
	}
	return s.repo.FindByIDForOrg(orgID, id)
}

// Status returns the lifecycle status of a certificate.
func (s *Service) Status(orgID, id string) (string, error) {
	cert, err := s.Get(orgID, id)
	if err != nil {
		return "", err
	}
	return cert.Status, nil
}

// ---------------------------------------------------------------------------
// Certbot issuer
// ---------------------------------------------------------------------------

// CertbotIssuer is the default Issuer that shells out to the certbot CLI.
type CertbotIssuer struct {
	baseDir string
}

// NewCertbotIssuer creates a certbot-backed Issuer.
func NewCertbotIssuer(baseDir string) *CertbotIssuer {
	return &CertbotIssuer{baseDir: baseDir}
}

// Issue runs certbot certonly for the given request.
func (c *CertbotIssuer) Issue(ctx context.Context, req Request) (*Certificate, error) {
	if _, err := exec.LookPath("certbot"); err != nil {
		return nil, fmt.Errorf("ssl: certbot binary not found in PATH: %w", err)
	}
	webroot := req.Webroot
	if webroot == "" {
		webroot = "/var/lib/razad/webroot"
	}
	args := []string{
		"certonly", "--webroot",
		"-w", webroot,
		"-d", req.Domain,
		"--email", req.Email,
		"--agree-tos",
		"--non-interactive",
		"--keep-until-expiring",
		"--cert-name", req.Domain,
	}
	if req.Staging {
		args = append(args, "--staging")
	}
	cmd := exec.CommandContext(ctx, "certbot", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ssl: certbot issue failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return &Certificate{
		Issuer:     "letsencrypt",
		CommonName: req.Domain,
		Status:     "issued",
		IssuedAt:   timePtr(time.Now()),
		ExpiresAt:  timePtr(time.Now().Add(90 * 24 * time.Hour)),
	}, nil
}

// Renew runs certbot renew for the given domain.
func (c *CertbotIssuer) Renew(ctx context.Context, domain string) (*Certificate, error) {
	if _, err := exec.LookPath("certbot"); err != nil {
		return nil, fmt.Errorf("ssl: certbot binary not found: %w", err)
	}
	cmd := exec.CommandContext(ctx, "certbot", "renew", "--cert-name", domain, "--non-interactive")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ssl: certbot renew failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return &Certificate{
		Issuer:     "letsencrypt",
		CommonName: domain,
		Status:     "renewed",
		RenewedAt:  timePtr(time.Now()),
		ExpiresAt:  timePtr(time.Now().Add(90 * 24 * time.Hour)),
	}, nil
}

func timePtr(t time.Time) *time.Time { return &t }

// ---------------------------------------------------------------------------
// Repository
// ---------------------------------------------------------------------------

// Repository persists certificate records.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a certificate repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// Create inserts a new certificate row.
func (r *Repository) Create(c *Certificate) error {
	var issuedAt, expiresAt, renewedAt sql.NullTime
	if c.IssuedAt != nil {
		issuedAt = sql.NullTime{Time: *c.IssuedAt, Valid: true}
	}
	if c.ExpiresAt != nil {
		expiresAt = sql.NullTime{Time: *c.ExpiresAt, Valid: true}
	}
	if c.RenewedAt != nil {
		renewedAt = sql.NullTime{Time: *c.RenewedAt, Valid: true}
	}
	_, err := r.db.Exec(
		`INSERT INTO certificates (id, organization_id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`,
		nullString(c.OrganizationID), c.DomainID, c.Issuer, c.Status, c.CommonName, c.Serial,
		nullableTime(issuedAt), nullableTime(expiresAt), nullableTime(renewedAt),
		c.LastError,
	)
	if err != nil {
		return fmt.Errorf("ssl: insert certificate: %w", err)
	}
	return nil
}

// Update mutates mutable fields.
func (r *Repository) Update(c *Certificate) error {
	if c.ID == "" {
		return errors.New("ssl: certificate id required")
	}
	var issuedAt, expiresAt, renewedAt sql.NullTime
	if c.IssuedAt != nil {
		issuedAt = sql.NullTime{Time: *c.IssuedAt, Valid: true}
	}
	if c.ExpiresAt != nil {
		expiresAt = sql.NullTime{Time: *c.ExpiresAt, Valid: true}
	}
	if c.RenewedAt != nil {
		renewedAt = sql.NullTime{Time: *c.RenewedAt, Valid: true}
	}
	_, err := r.db.Exec(
		`UPDATE certificates
		 SET organization_id = COALESCE(NULLIF(?, ''), organization_id),
		     domain_id = ?, issuer = ?, status = ?, common_name = ?, serial = ?,
		     issued_at = ?, expires_at = ?, renewed_at = ?, last_error = ?, updated_at = datetime('now')
		 WHERE id = ?`,
		c.OrganizationID, c.DomainID, c.Issuer, c.Status, c.CommonName, c.Serial,
		nullableTime(issuedAt), nullableTime(expiresAt), nullableTime(renewedAt),
		c.LastError, c.ID,
	)
	if err != nil {
		return fmt.Errorf("ssl: update certificate: %w", err)
	}
	return nil
}

// SetStatus updates only the status (and last_error when failing).
func (r *Repository) SetStatus(id, status string) error {
	_, err := r.db.Exec(
		`UPDATE certificates SET status = ?, updated_at = datetime('now') WHERE id = ?`,
		status, id,
	)
	return err
}

// FindByIDForOrg retrieves a certificate scoped to its organization.
func (r *Repository) FindByIDForOrg(orgID, id string) (*Certificate, error) {
	c := &Certificate{}
	var issuedAt, expiresAt, renewedAt sql.NullTime
	var domainID, serial, lastError, org sql.NullString
	err := r.db.QueryRow(
		`SELECT id, organization_id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at
		 FROM certificates WHERE id = ? AND organization_id = ?`, id, orgID,
	).Scan(&c.ID, &org, &domainID, &c.Issuer, &c.Status, &c.CommonName, &serial,
		&issuedAt, &expiresAt, &renewedAt, &lastError, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("ssl: find by id: %w", err)
	}
	c.OrganizationID = org.String
	c.DomainID = domainID.String
	c.Serial = serial.String
	c.LastError = lastError.String
	if issuedAt.Valid {
		c.IssuedAt = &issuedAt.Time
	}
	if expiresAt.Valid {
		c.ExpiresAt = &expiresAt.Time
	}
	if renewedAt.Valid {
		c.RenewedAt = &renewedAt.Time
	}
	return c, nil
}

// FindByDomainForOrg returns the most recent certificate for a domain in one
// organization.
func (r *Repository) FindByDomainForOrg(domain, orgID string) (*Certificate, error) {
	c := &Certificate{}
	var issuedAt, expiresAt, renewedAt sql.NullTime
	var domainID, serial, lastError, org sql.NullString
	err := r.db.QueryRow(
		`SELECT id, organization_id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at
		 FROM certificates WHERE common_name = ? AND organization_id = ?
		 ORDER BY created_at DESC LIMIT 1`, domain, orgID,
	).Scan(&c.ID, &org, &domainID, &c.Issuer, &c.Status, &c.CommonName, &serial,
		&issuedAt, &expiresAt, &renewedAt, &lastError, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("ssl: find by domain: %w", err)
	}
	c.OrganizationID = org.String
	c.DomainID = domainID.String
	c.Serial = serial.String
	c.LastError = lastError.String
	if issuedAt.Valid {
		c.IssuedAt = &issuedAt.Time
	}
	if expiresAt.Valid {
		c.ExpiresAt = &expiresAt.Time
	}
	if renewedAt.Valid {
		c.RenewedAt = &renewedAt.Time
	}
	return c, nil
}

// ListByOrg returns certificates owned by one organization.
func (r *Repository) ListByOrg(orgID string) ([]Certificate, error) {
	rows, err := r.db.Query(
		`SELECT id, organization_id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at
		 FROM certificates WHERE organization_id = ? ORDER BY created_at DESC`, orgID)
	if err != nil {
		return nil, fmt.Errorf("ssl: list: %w", err)
	}
	defer rows.Close()
	var out []Certificate
	for rows.Next() {
		var c Certificate
		var issuedAt, expiresAt, renewedAt sql.NullTime
		var domainID, serial, lastError, org sql.NullString
		if err := rows.Scan(&c.ID, &org, &domainID, &c.Issuer, &c.Status, &c.CommonName, &serial,
			&issuedAt, &expiresAt, &renewedAt, &lastError, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("ssl: scan certificate: %w", err)
		}
		c.OrganizationID = org.String
		c.DomainID = domainID.String
		c.Serial = serial.String
		c.LastError = lastError.String
		if issuedAt.Valid {
			c.IssuedAt = &issuedAt.Time
		}
		if expiresAt.Valid {
			c.ExpiresAt = &expiresAt.Time
		}
		if renewedAt.Valid {
			c.RenewedAt = &renewedAt.Time
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// FindByID retrieves a certificate by ID.
func (r *Repository) FindByID(id string) (*Certificate, error) {
	c := &Certificate{}
	var issuedAt, expiresAt, renewedAt sql.NullTime
	var domainID, serial, lastError sql.NullString
	err := r.db.QueryRow(
		`SELECT id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at
		 FROM certificates WHERE id = ?`, id,
	).Scan(&c.ID, &domainID, &c.Issuer, &c.Status, &c.CommonName, &serial,
		&issuedAt, &expiresAt, &renewedAt, &lastError, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("ssl: find by id: %w", err)
	}
	c.DomainID = domainID.String
	c.Serial = serial.String
	c.LastError = lastError.String
	if issuedAt.Valid {
		c.IssuedAt = &issuedAt.Time
	}
	if expiresAt.Valid {
		c.ExpiresAt = &expiresAt.Time
	}
	if renewedAt.Valid {
		c.RenewedAt = &renewedAt.Time
	}
	return c, nil
}

// FindByDomain returns the certificate for a domain (most recent).
func (r *Repository) FindByDomain(domain string) (*Certificate, error) {
	c := &Certificate{}
	var issuedAt, expiresAt, renewedAt sql.NullTime
	var domainID, serial, lastError sql.NullString
	err := r.db.QueryRow(
		`SELECT id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at
		 FROM certificates WHERE common_name = ? ORDER BY created_at DESC LIMIT 1`, domain,
	).Scan(&c.ID, &domainID, &c.Issuer, &c.Status, &c.CommonName, &serial,
		&issuedAt, &expiresAt, &renewedAt, &lastError, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("ssl: find by domain: %w", err)
	}
	c.DomainID = domainID.String
	c.Serial = serial.String
	c.LastError = lastError.String
	if issuedAt.Valid {
		c.IssuedAt = &issuedAt.Time
	}
	if expiresAt.Valid {
		c.ExpiresAt = &expiresAt.Time
	}
	if renewedAt.Valid {
		c.RenewedAt = &renewedAt.Time
	}
	return c, nil
}

// List returns all certificates.
func (r *Repository) List() ([]Certificate, error) {
	rows, err := r.db.Query(
		`SELECT id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at
		 FROM certificates ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("ssl: list: %w", err)
	}
	defer rows.Close()
	var out []Certificate
	for rows.Next() {
		var c Certificate
		var issuedAt, expiresAt, renewedAt sql.NullTime
		var domainID, serial, lastError sql.NullString
		if err := rows.Scan(&c.ID, &domainID, &c.Issuer, &c.Status, &c.CommonName, &serial,
			&issuedAt, &expiresAt, &renewedAt, &lastError, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("ssl: list scan: %w", err)
		}
		c.DomainID = domainID.String
		c.Serial = serial.String
		c.LastError = lastError.String
		if issuedAt.Valid {
			c.IssuedAt = &issuedAt.Time
		}
		if expiresAt.Valid {
			c.ExpiresAt = &expiresAt.Time
		}
		if renewedAt.Valid {
			c.RenewedAt = &renewedAt.Time
		}
		out = append(out, c)
	}
	return out, nil
}

// FindExpiringSoon returns certificates that expire within `window`.
func (r *Repository) FindExpiringSoon(window time.Duration) ([]Certificate, error) {
	cutoff := time.Now().Add(window)
	rows, err := r.db.Query(
		`SELECT id, domain_id, issuer, status, common_name, serial, issued_at, expires_at, renewed_at, last_error, created_at, updated_at
		 FROM certificates WHERE expires_at IS NOT NULL AND expires_at <= ? AND status NOT IN ('expired', 'superseded')`,
		cutoff,
	)
	if err != nil {
		return nil, fmt.Errorf("ssl: find expiring: %w", err)
	}
	defer rows.Close()
	var out []Certificate
	for rows.Next() {
		var c Certificate
		var issuedAt, expiresAt, renewedAt sql.NullTime
		var domainID, serial, lastError sql.NullString
		if err := rows.Scan(&c.ID, &domainID, &c.Issuer, &c.Status, &c.CommonName, &serial,
			&issuedAt, &expiresAt, &renewedAt, &lastError, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("ssl: expiring scan: %w", err)
		}
		c.DomainID = domainID.String
		c.Serial = serial.String
		c.LastError = lastError.String
		if issuedAt.Valid {
			c.IssuedAt = &issuedAt.Time
		}
		if expiresAt.Valid {
			c.ExpiresAt = &expiresAt.Time
		}
		if renewedAt.Valid {
			c.RenewedAt = &renewedAt.Time
		}
		out = append(out, c)
	}
	return out, nil
}

// Delete removes a certificate row.
func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM certificates WHERE id = ?`, id)
	return err
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullableTime(t sql.NullTime) any {
	if !t.Valid {
		return nil
	}
	return t.Time
}

// ---------------------------------------------------------------------------
// Validation
// ---------------------------------------------------------------------------

var domainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

func validateDomain(host string) error {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" {
		return fmt.Errorf("empty domain")
	}
	if net.ParseIP(host) != nil {
		return fmt.Errorf("domain must not be an IP address")
	}
	if !domainRe.MatchString(host) {
		return fmt.Errorf("domain %q is not valid", host)
	}
	return nil
}

// MemberIsAdmin reports whether the user administers the organization. The
// certificates table predates organizations, so this is the ownership check
// that keeps a member from deleting daemon-wide certificate records.
func (r *Repository) MemberIsAdmin(orgID, userID string) (bool, error) {
	var n int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM organization_members
		 WHERE organization_id = ? AND user_id = ? AND role = 'admin'`,
		orgID, userID,
	).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("ssl: member admin check: %w", err)
	}
	return n > 0, nil
}

// Delete removes a certificate record.
func (s *Service) Delete(ctx context.Context, actorID, orgID, id string) error {
	if s.repo == nil {
		return errors.New("ssl: repository not configured")
	}
	if orgID == "" {
		return ErrOrgRequired
	}
	admin, err := s.repo.MemberIsAdmin(orgID, actorID)
	if err != nil {
		return err
	}
	if !admin {
		return ErrForbidden
	}
	cert, err := s.repo.FindByIDForOrg(orgID, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if cert.Status == "issuing" || cert.Status == "renewing" {
		return ErrInProgress
	}
	if err := s.repo.Delete(id); err != nil {
		return err
	}
	// Remove Razad's local copy when the domain is a plain name. certbot's own
	// store under /etc/letsencrypt is untouched: deleting the record neither
	// revokes the certificate nor removes it from the CA.
	if certPath, keyPath, err := s.Paths(cert.CommonName); err == nil {
		_ = os.Remove(certPath)
		_ = os.Remove(keyPath)
		_ = os.Remove(filepath.Dir(certPath))
	}
	s.record(ctx, actorID, "ssl.delete", "certificate", id, map[string]any{
		"domain": cert.CommonName,
		"status": cert.Status,
	})
	return nil
}
