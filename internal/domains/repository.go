package domains

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
)

// Repository handles persistence for domains and bindings.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a new domains repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const domainColumns = `id, organization_id, name, target_port, tls_enabled, status, verification_token, created_at, updated_at`

// Create inserts a new domain record.
func (r *Repository) Create(orgID, name string, targetPort int, tlsEnabled bool) (*Domain, error) {
	d := &Domain{}
	var tlsInt int
	if tlsEnabled {
		tlsInt = 1
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("domains: token: %w", err)
	}
	d.VerificationToken = hex.EncodeToString(raw)
	err := r.db.QueryRow(
		`INSERT INTO domains (id, organization_id, name, target_port, tls_enabled, status, verification_token, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, 'pending', ?, datetime('now'), datetime('now'))
		 RETURNING `+domainColumns,
		orgID, name, targetPort, tlsInt, d.VerificationToken,
	).Scan(&d.ID, &d.OrganizationID, &d.Name, &d.TargetPort, &d.TLSEnabled, &d.Status, &d.VerificationToken, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("domains: create: %w", err)
	}
	return d, nil
}

// FindByID retrieves a domain by ID.
func (r *Repository) FindByIDForOrg(orgID, id string) (*Domain, error) {
	d := &Domain{}
	err := r.db.QueryRow(
		`SELECT `+domainColumns+`
		 FROM domains WHERE id = ? AND organization_id = ?`, id, orgID,
	).Scan(&d.ID, &d.OrganizationID, &d.Name, &d.TargetPort, &d.TLSEnabled, &d.Status, &d.VerificationToken, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return d, nil
}

func (r *Repository) FindByID(id string) (*Domain, error) {
	d := &Domain{}
	err := r.db.QueryRow(
		`SELECT `+domainColumns+` FROM domains WHERE id = ?`, id,
	).Scan(&d.ID, &d.OrganizationID, &d.Name, &d.TargetPort, &d.TLSEnabled, &d.Status, &d.VerificationToken, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("domains: find by id: %w", err)
	}
	return d, nil
}

// FindByName retrieves a domain by its DNS name.
func (r *Repository) FindByName(name string) (*Domain, error) {
	d := &Domain{}
	err := r.db.QueryRow(
		`SELECT `+domainColumns+` FROM domains WHERE name = ?`, name,
	).Scan(&d.ID, &d.OrganizationID, &d.Name, &d.TargetPort, &d.TLSEnabled, &d.Status, &d.VerificationToken, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("domains: find by name: %w", err)
	}
	return d, nil
}

// ListForOrg returns all domains owned by an organization.
func (r *Repository) ListForOrg(orgID string) ([]Domain, error) {
	rows, err := r.db.Query(
		`SELECT `+domainColumns+` FROM domains WHERE organization_id = ? ORDER BY name`, orgID,
	)
	if err != nil {
		return nil, fmt.Errorf("domains: list: %w", err)
	}
	defer rows.Close()
	var out []Domain
	for rows.Next() {
		var d Domain
		if err := rows.Scan(&d.ID, &d.OrganizationID, &d.Name, &d.TargetPort, &d.TLSEnabled, &d.Status, &d.VerificationToken, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("domains: list scan: %w", err)
		}
		out = append(out, d)
	}
	return out, nil
}

// Update mutates mutable fields on a domain.
func (r *Repository) Update(id string, targetPort *int, tlsEnabled *bool) (*Domain, error) {
	d, err := r.FindByID(id)
	if err != nil {
		return nil, err
	}
	if targetPort != nil {
		d.TargetPort = *targetPort
	}
	if tlsEnabled != nil {
		d.TLSEnabled = *tlsEnabled
	}
	var tlsInt int
	if d.TLSEnabled {
		tlsInt = 1
	}
	if _, err := r.db.Exec(
		`UPDATE domains SET target_port = ?, tls_enabled = ?, updated_at = datetime('now') WHERE id = ?`,
		d.TargetPort, tlsInt, id,
	); err != nil {
		return nil, fmt.Errorf("domains: update: %w", err)
	}
	return d, nil
}

// DomainVerified reports whether name belongs to org and is active.
func (r *Repository) DomainVerified(orgID, name string) (bool, error) {
	d, err := r.FindByName(name)
	if err != nil {
		return false, err
	}
	return d.OrganizationID == orgID && d.Status == "active", nil
}

// PortInOrg reports whether a port is allocated to an app in the organization.
// A free-form domain target_port is not proof of ownership; the app row is.
func (r *Repository) PortInOrg(orgID string, port int) (bool, error) {
	var exists int
	err := r.db.QueryRow(`SELECT 1 FROM apps a JOIN projects p ON p.id = a.project_id WHERE p.organization_id = ? AND a.port = ? LIMIT 1`, orgID, port).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// SetStatus updates the domain status.
func (r *Repository) SetStatus(id, status string) error {
	_, err := r.db.Exec(
		`UPDATE domains SET status = ?, updated_at = datetime('now') WHERE id = ?`,
		status, id,
	)
	return err
}

// Delete removes a domain (cascades via FK).
func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM domains WHERE id = ?`, id)
	return err
}

// ---------------------------------------------------------------------------
// Bindings
// ---------------------------------------------------------------------------

// CreateBinding inserts a new binding.
func (r *Repository) CreateBinding(domainID, appID string, port int, pathPrefix string) (*Binding, error) {
	b := &Binding{}
	err := r.db.QueryRow(
		`INSERT INTO domain_bindings (id, domain_id, app_id, port, path_prefix, created_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, datetime('now'))
		 ON CONFLICT(domain_id, app_id) DO UPDATE SET port = excluded.port, path_prefix = excluded.path_prefix
		 RETURNING id, domain_id, app_id, port, path_prefix, created_at`,
		domainID, appID, port, pathPrefix,
	).Scan(&b.ID, &b.DomainID, &b.AppID, &b.Port, &b.PathPrefix, &b.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("domains: create binding: %w", err)
	}
	return b, nil
}

// DeleteBinding removes a binding by domain+app.
func (r *Repository) DeleteBinding(domainID, appID string) error {
	res, err := r.db.Exec(
		`DELETE FROM domain_bindings WHERE domain_id = ? AND app_id = ?`,
		domainID, appID,
	)
	if err != nil {
		return fmt.Errorf("domains: delete binding: %w", err)
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("domains: binding not found")
	}
	return nil
}

// ListBindings returns all bindings for a domain.
func (r *Repository) ListBindings(domainID string) ([]Binding, error) {
	rows, err := r.db.Query(
		`SELECT id, domain_id, app_id, port, path_prefix, created_at
		 FROM domain_bindings WHERE domain_id = ? ORDER BY created_at`, domainID,
	)
	if err != nil {
		return nil, fmt.Errorf("domains: list bindings: %w", err)
	}
	defer rows.Close()
	var out []Binding
	for rows.Next() {
		var b Binding
		if err := rows.Scan(&b.ID, &b.DomainID, &b.AppID, &b.Port, &b.PathPrefix, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("domains: list bindings scan: %w", err)
		}
		out = append(out, b)
	}
	return out, nil
}

// DeleteBindingsByApp removes all bindings referencing an app. Used when an
// app is deleted.
func (r *Repository) DeleteBindingsByApp(appID string) error {
	_, err := r.db.Exec(`DELETE FROM domain_bindings WHERE app_id = ?`, appID)
	return err
}

// DomainInOrg reports whether a domain name belongs to an organization.
func (r *Repository) DomainInOrg(orgID, name string) (bool, error) {
	var n int
	if err := r.db.QueryRow(`SELECT COUNT(1) FROM domains WHERE organization_id = ? AND name = ?`, orgID, name).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}
