package projects

import (
	"database/sql"
	"fmt"
)

// Repository handles project persistence.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a projects repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const projectColumns = `id, organization_id, name, slug, created_at, updated_at`

// appCountExpr counts the apps in a project; queries alias the projects table
// as p so the subquery stays valid in every scan.
const appCountExpr = `(SELECT COUNT(*) FROM apps a WHERE a.project_id = p.id)`

// Create inserts a new project.
func (r *Repository) Create(orgID, name, slug string) (*Project, error) {
	p := &Project{}
	err := r.db.QueryRow(
		`INSERT INTO projects (id, organization_id, name, slug, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, datetime('now'), datetime('now'))
		 RETURNING `+projectColumns+`, 0`,
		orgID, name, slug,
	).Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.CreatedAt, &p.UpdatedAt, &p.AppCount)
	if err != nil {
		return nil, fmt.Errorf("projects: create: %w", err)
	}
	return p, nil
}

// FindByID retrieves a project by ID.
func (r *Repository) FindByID(id string) (*Project, error) {
	p := &Project{}
	err := r.db.QueryRow(
		`SELECT p.id, p.organization_id, p.name, p.slug, p.created_at, p.updated_at, `+appCountExpr+`
		 FROM projects p WHERE p.id = ?`, id,
	).Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.CreatedAt, &p.UpdatedAt, &p.AppCount)
	if err != nil {
		return nil, fmt.Errorf("projects: find: %w", err)
	}
	return p, nil
}

// FindByOrgSlug retrieves a project by org + slug.
func (r *Repository) FindByOrgSlug(orgID, slug string) (*Project, error) {
	p := &Project{}
	err := r.db.QueryRow(
		`SELECT p.id, p.organization_id, p.name, p.slug, p.created_at, p.updated_at, `+appCountExpr+`
		 FROM projects p WHERE p.organization_id = ? AND p.slug = ?`,
		orgID, slug,
	).Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.CreatedAt, &p.UpdatedAt, &p.AppCount)
	if err != nil {
		return nil, fmt.Errorf("projects: find by slug: %w", err)
	}
	return p, nil
}

// ListForOrg returns all projects in an organization, with app counts.
func (r *Repository) ListForOrg(orgID string) ([]Project, error) {
	rows, err := r.db.Query(
		`SELECT p.id, p.organization_id, p.name, p.slug, p.created_at, p.updated_at, `+appCountExpr+`
		 FROM projects p WHERE p.organization_id = ? ORDER BY p.name`, orgID,
	)
	if err != nil {
		return nil, fmt.Errorf("projects: list: %w", err)
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Slug, &p.CreatedAt, &p.UpdatedAt, &p.AppCount); err != nil {
			return nil, fmt.Errorf("projects: scan: %w", err)
		}
		out = append(out, p)
	}
	return out, nil
}

// CountApps returns how many apps live in the project.
func (r *Repository) CountApps(projectID string) (int, error) {
	var n int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM apps WHERE project_id = ?`, projectID).Scan(&n); err != nil {
		return 0, fmt.Errorf("projects: count apps: %w", err)
	}
	return n, nil
}

// Update mutates mutable fields.
func (r *Repository) Update(id string, name, slug *string) (*Project, error) {
	existing, err := r.FindByID(id)
	if err != nil {
		return nil, err
	}
	if name != nil {
		existing.Name = *name
	}
	if slug != nil {
		existing.Slug = *slug
	}
	if _, err := r.db.Exec(
		`UPDATE projects SET name = ?, slug = ?, updated_at = datetime('now') WHERE id = ?`,
		existing.Name, existing.Slug, id,
	); err != nil {
		return nil, fmt.Errorf("projects: update: %w", err)
	}
	return existing, nil
}

// Delete removes a project.
func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM projects WHERE id = ?`, id)
	return err
}

// IsMember checks whether the user is a member of the project's org.
func (r *Repository) IsMember(projectID, userID string) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*) FROM projects p
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE p.id = ? AND om.user_id = ?`,
		projectID, userID,
	).Scan(&count)
	return count > 0, err
}
