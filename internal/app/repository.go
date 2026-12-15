package app

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/razad/razad/internal/domain"
	"github.com/razad/razad/internal/org"
)

// Repository handles app-related database operations.
type Repository struct {
	db *sql.DB
}

// NewRepository creates an app repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const appColumns = `a.id, a.project_id, a.name, a.slug, a.git_url, a.source_type,
	a.runtime, a.start_cmd, a.build_cmd, a.domain_id, a.port, a.status,
	a.created_at, a.updated_at`

const appBareColumns = `id, project_id, name, slug, git_url, source_type,
	runtime, start_cmd, build_cmd, domain_id, port, status,
	created_at, updated_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanApp(row scanner) (*domain.App, error) {
	app := &domain.App{}
	var gitURL sql.NullString
	var startCmd sql.NullString
	var buildCmd sql.NullString
	var domainID sql.NullString
	if err := row.Scan(
		&app.ID, &app.ProjectID, &app.Name, &app.Slug, &gitURL, &app.SourceType,
		&app.Runtime, &startCmd, &buildCmd, &domainID, &app.Port, &app.Status,
		&app.CreatedAt, &app.UpdatedAt,
	); err != nil {
		return nil, err
	}
	app.GitURL = gitURL.String
	app.StartCmd = startCmd.String
	app.BuildCmd = buildCmd.String
	app.DomainID = domainID.String
	return app, nil
}

func scanApps(rows *sql.Rows) ([]domain.App, error) {
	var apps []domain.App
	for rows.Next() {
		var a domain.App
		var gitURL, startCmd, buildCmd, domainID sql.NullString
		if err := rows.Scan(
			&a.ID, &a.ProjectID, &a.Name, &a.Slug, &gitURL, &a.SourceType,
			&a.Runtime, &startCmd, &buildCmd, &domainID, &a.Port, &a.Status,
			&a.CreatedAt, &a.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("app: list scan: %w", err)
		}
		a.GitURL = gitURL.String
		a.StartCmd = startCmd.String
		a.BuildCmd = buildCmd.String
		a.DomainID = domainID.String
		apps = append(apps, a)
	}
	return apps, nil
}

// ---------------------------------------------------------------------------
// Access helpers
// ---------------------------------------------------------------------------

func (r *Repository) canAccessProject(userID, projectID string) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*)
		 FROM projects p
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE p.id = ? AND om.user_id = ?`,
		projectID, userID,
	).Scan(&count)
	return count > 0, err
}

func (r *Repository) canAccessApp(userID, appID string) (bool, error) {
	var count int
	err := r.db.QueryRow(
		`SELECT COUNT(*)
		 FROM apps a
		 JOIN projects p ON p.id = a.project_id
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE a.id = ? AND om.user_id = ?`,
		appID, userID,
	).Scan(&count)
	return count > 0, err
}

func (r *Repository) firstProjectForOrg(orgID string) (string, error) {
	var projectID string
	err := r.db.QueryRow(
		`SELECT id FROM projects WHERE organization_id = ? ORDER BY created_at, id LIMIT 1`, orgID,
	).Scan(&projectID)
	return projectID, err
}

func (r *Repository) ensureProjectInOrg(orgID string) (string, error) {
	var projectID string
	err := r.db.QueryRow(
		`INSERT INTO projects (id, organization_id, name, slug, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, 'Default Project', 'default', datetime('now'), datetime('now'))
		 ON CONFLICT(organization_id, slug) DO UPDATE SET name = excluded.name
		 RETURNING id`, orgID,
	).Scan(&projectID)
	if err != nil {
		return "", fmt.Errorf("app: ensure project: %w", err)
	}
	return projectID, nil
}

func (r *Repository) firstProjectForUser(userID string) (string, error) {
	var projectID string
	err := r.db.QueryRow(
		`SELECT p.id
		 FROM projects p
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE om.user_id = ?
		 ORDER BY p.created_at, p.id
		 LIMIT 1`,
		userID,
	).Scan(&projectID)
	if err != nil {
		return "", err
	}
	return projectID, nil
}

func (r *Repository) ensurePersonalProjectForUser(userID string) (string, error) {
	// The personal workspace is shared with the project service, which needs the
	// organization before any app exists. Keep one implementation in org.
	_, projectID, err := org.EnsurePersonal(r.db, userID)
	if err != nil {
		return "", fmt.Errorf("app: ensure project: %w", err)
	}
	return projectID, nil
}

func (r *Repository) resolveProjectForCreate(userID, orgID, requestedProjectID string) (string, error) {
	if requestedProjectID == "" || requestedProjectID == "default" {
		if orgID == "" {
			if projectID, err := r.firstProjectForUser(userID); err == nil {
				return projectID, nil
			}
			return r.ensurePersonalProjectForUser(userID)
		}
		projectID, err := r.firstProjectForOrg(orgID)
		if err == nil {
			return projectID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("app: resolve project: %w", err)
		}
		return r.ensureProjectInOrg(orgID)
	}

	if orgID != "" {
		var n int
		if err := r.db.QueryRow(
			`SELECT COUNT(*) FROM projects WHERE id = ? AND organization_id = ?`,
			requestedProjectID, orgID).Scan(&n); err != nil {
			return "", fmt.Errorf("app: check project access: %w", err)
		}
		if n == 0 {
			return "", ErrProjectUnavailable
		}
		return requestedProjectID, nil
	}

	allowed, err := r.canAccessProject(userID, requestedProjectID)
	if err != nil {
		return "", fmt.Errorf("app: check project access: %w", err)
	}
	if !allowed {
		return "", ErrProjectUnavailable
	}
	return requestedProjectID, nil
}

// slugify derives a URL-safe slug from an arbitrary name. Falls back to a
// hash-derived slug for names that contain no usable characters.
func slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == ' ' || r == '-' || r == '_' || r == '.':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "app"
	}
	if len(out) > 50 {
		out = out[:50]
	}
	return out
}

// uniqueAppSlug finds a slug that does not collide within the project. If
// the base slug is unused, it is returned as-is; otherwise a numeric suffix
// is appended.
func (r *Repository) uniqueAppSlug(projectID, base string) (string, error) {
	candidate := base
	for i := 1; i < 1000; i++ {
		var count int
		err := r.db.QueryRow(
			`SELECT COUNT(*) FROM apps WHERE project_id = ? AND slug = ?`,
			projectID, candidate,
		).Scan(&count)
		if err != nil {
			return "", fmt.Errorf("app: check slug uniqueness: %w", err)
		}
		if count == 0 {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i+1)
	}
	return "", fmt.Errorf("app: could not allocate unique slug for base %q", base)
}

// ---------------------------------------------------------------------------
// Apps
// ---------------------------------------------------------------------------

// CreateForUser inserts a new app if the user can access the project.
func (r *Repository) CreateForUser(userID, orgID, projectID, name, gitURL, runtime, startCmd string) (*domain.App, error) {
	resolvedProjectID, err := r.resolveProjectForCreate(userID, orgID, projectID)
	if err != nil {
		return nil, err
	}

	slug, err := r.uniqueAppSlug(resolvedProjectID, slugify(name))
	if err != nil {
		return nil, err
	}

	sourceType := "git"
	if gitURL == "" {
		sourceType = "upload"
	}

	app := &domain.App{}
	var gitURLOut, startCmdOut, buildCmd, domainID sql.NullString
	err = r.db.QueryRow(
		`INSERT INTO apps (id, project_id, name, slug, git_url, source_type, runtime, start_cmd, port, status, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(port), 2999) + 1 FROM apps), 'created', datetime('now'), datetime('now'))
		 RETURNING `+appBareColumns,
		resolvedProjectID, name, slug, nullable(gitURL), sourceType, runtime, nullable(startCmd),
	).Scan(
		&app.ID, &app.ProjectID, &app.Name, &app.Slug, &gitURLOut, &app.SourceType,
		&app.Runtime, &startCmdOut, &buildCmd, &domainID, &app.Port, &app.Status,
		&app.CreatedAt, &app.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("app: create: %w", err)
	}
	app.GitURL = gitURLOut.String
	app.StartCmd = startCmdOut.String
	app.BuildCmd = buildCmd.String
	app.DomainID = domainID.String
	return app, nil
}

// FindByIDForUser retrieves an app by ID for an authorized user.
// NameByID returns an app's name without a user scope; it is used for log and
// notification text where the caller already holds an internal app id.
func (r *Repository) NameByID(id string) (string, error) {
	var nama string
	err := r.db.QueryRow(`SELECT name FROM apps WHERE id = ?`, id).Scan(&nama)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return nama, err
}

// AppInOrg reports whether an app belongs to the given organization.
func (r *Repository) AppInOrg(orgID, appID string) (bool, error) {
	var n int
	err := r.db.QueryRow(
		`SELECT COUNT(1) FROM apps a
		 JOIN organization_members m ON m.organization_id = a.organization_id
		 WHERE a.id = ? AND m.organization_id = ?`, appID, orgID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r *Repository) FindByIDForUser(userID, id string) (*domain.App, error) {
	row := r.db.QueryRow(
		`SELECT `+appColumns+`
		 FROM apps a
		 JOIN projects p ON p.id = a.project_id
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE a.id = ? AND om.user_id = ?`,
		id, userID,
	)
	return scanApp(row)
}

// CountRunningInOrg counts the apps currently running for an organization,
// which the policy guard needs before a deploy or restart.
func (r *Repository) CountRunningInOrg(orgID string) (int, error) {
	var n int
	err := r.db.QueryRow(
		`SELECT COUNT(*)
		 FROM apps a
		 JOIN projects p ON p.id = a.project_id
		 WHERE p.organization_id = ? AND a.status = 'running'`, orgID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("app: count running in org: %w", err)
	}
	return n, nil
}

// RecentDeployment is one deployment joined with its app's name, used by the
// global Deployments page.
type RecentDeployment struct {
	domain.AppDeployment
	AppName string
}

// RecentDeploymentsForUser returns the newest deployments across every app the
// user can see.
func (r *Repository) RecentDeploymentsForUser(userID string, limit int) ([]RecentDeployment, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(
		`SELECT d.id, d.app_id, a.name, d.version, d.status, COALESCE(d.log, ''),
		        d.created_at, d.updated_at
		 FROM app_deployments d
		 JOIN apps a ON a.id = d.app_id
		 JOIN projects p ON p.id = a.project_id
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE om.user_id = ?
		 ORDER BY d.created_at DESC, d.id DESC
		 LIMIT ?`,
		userID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("app: recent deployments: %w", err)
	}
	defer rows.Close()

	out := []RecentDeployment{}
	for rows.Next() {
		var d RecentDeployment
		if err := rows.Scan(&d.ID, &d.AppID, &d.AppName, &d.Version, &d.Status, &d.Log,
			&d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("app: scan recent deployment: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// AppVisibleToUser reports whether the user may see an app.
func (r *Repository) AppVisibleToUser(userID, appID string) (bool, error) {
	var n int
	err := r.db.QueryRow(
		`SELECT 1
		 FROM apps a
		 JOIN projects p ON p.id = a.project_id
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE a.id = ? AND om.user_id = ?`,
		appID, userID,
	).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("app: visible: %w", err)
	}
	return true, nil
}

// ListAllForUser returns all apps the user is allowed to see.
func (r *Repository) ListAllForUser(userID string) ([]domain.App, error) {
	rows, err := r.db.Query(
		`SELECT `+appColumns+`
		 FROM apps a
		 JOIN projects p ON p.id = a.project_id
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE om.user_id = ?
		 ORDER BY a.name`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("app: list all: %w", err)
	}
	defer rows.Close()
	return scanApps(rows)
}

// ListRunningAll returns every app whose row still claims to be running.
// Startup reconciliation uses it; it is not user-scoped by design.
func (r *Repository) ListRunningAll() ([]domain.App, error) {
	rows, err := r.db.Query(`SELECT ` + appBareColumns + ` FROM apps WHERE status = 'running'`)
	if err != nil {
		return nil, fmt.Errorf("app: list running: %w", err)
	}
	defer rows.Close()
	return scanApps(rows)
}

// ListByProjectForUser returns all apps in a project if the user can access it.
func (r *Repository) ListByProjectForUser(userID, projectID string) ([]domain.App, error) {
	rows, err := r.db.Query(
		`SELECT `+appColumns+`
		 FROM apps a
		 JOIN projects p ON p.id = a.project_id
		 JOIN organization_members om ON om.organization_id = p.organization_id
		 WHERE p.id = ? AND om.user_id = ?
		 ORDER BY a.name`,
		projectID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("app: list by project: %w", err)
	}
	defer rows.Close()
	return scanApps(rows)
}

// UpdateDetails rewrites the editable fields of an app. Nil fields are left
// untouched, so a PATCH only changes what the caller sent. The slug is
// deliberately immutable: deployment directories and URLs are derived from it.
func (r *Repository) UpdateDetails(id string, name, gitURL, runtime, startCmd *string) error {
	sets := make([]string, 0, 5)
	args := make([]any, 0, 5)
	if name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *name)
	}
	if gitURL != nil {
		sets = append(sets, "git_url = ?")
		args = append(args, nullable(*gitURL))
	}
	if runtime != nil {
		sets = append(sets, "runtime = ?")
		args = append(args, *runtime)
	}
	if startCmd != nil {
		sets = append(sets, "start_cmd = ?")
		args = append(args, nullable(*startCmd))
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = datetime('now')")
	args = append(args, id)
	if _, err := r.db.Exec(`UPDATE apps SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return fmt.Errorf("app: update details: %w", err)
	}
	return nil
}

// UpdateStatus updates the status of an app.
func (r *Repository) UpdateStatus(id, status string) error {
	_, err := r.db.Exec(
		`UPDATE apps SET status = ?, updated_at = datetime('now') WHERE id = ?`,
		status, id,
	)
	return err
}

// SetSourceType updates an app's source_type (e.g. from "git" to "upload").
func (r *Repository) SetSourceType(id, sourceType string) error {
	_, err := r.db.Exec(
		`UPDATE apps SET source_type = ?, updated_at = datetime('now') WHERE id = ?`,
		sourceType, id,
	)
	return err
}

// Delete removes an app by ID.
func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM apps WHERE id = ?`, id)
	return err
}

// ---------------------------------------------------------------------------
// Deployments
// ---------------------------------------------------------------------------

// CreateDeployment inserts a deployment record.
func (r *Repository) CreateDeployment(appID, version string) (*domain.AppDeployment, error) {
	d := &domain.AppDeployment{}

	err := r.db.QueryRow(
		`INSERT INTO app_deployments (id, app_id, version, status, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, 'pending', datetime('now'), datetime('now'))
		 RETURNING id, app_id, version, status, created_at, updated_at`,
		appID, version,
	).Scan(&d.ID, &d.AppID, &d.Version, &d.Status, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("app: create deployment: %w", err)
	}
	return d, nil
}

// UpdateDeploymentStatus updates the status and log of a deployment.
func (r *Repository) UpdateDeploymentStatus(id, status, log string) error {
	_, err := r.db.Exec(
		`UPDATE app_deployments SET status = ?, log = ?, updated_at = datetime('now') WHERE id = ?`,
		status, log, id,
	)
	return err
}

// ListDeployments returns deployments for an app, most recent first.
func (r *Repository) ListDeployments(appID string) ([]domain.AppDeployment, error) {
	rows, err := r.db.Query(
		`SELECT id, app_id, version, status, log, created_at, updated_at
		 FROM app_deployments WHERE app_id = ? ORDER BY created_at DESC LIMIT 20`, appID,
	)
	if err != nil {
		return nil, fmt.Errorf("app: list deployments: %w", err)
	}
	defer rows.Close()

	var deploys []domain.AppDeployment
	for rows.Next() {
		var d domain.AppDeployment
		if err := rows.Scan(&d.ID, &d.AppID, &d.Version, &d.Status, &d.Log, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("app: list deployments scan: %w", err)
		}
		deploys = append(deploys, d)
	}
	return deploys, nil
}

// FindDeploymentByID returns a single deployment by ID.
func (r *Repository) FindDeploymentByID(id string) (*domain.AppDeployment, error) {
	d := &domain.AppDeployment{}
	err := r.db.QueryRow(
		`SELECT id, app_id, version, status, log, created_at, updated_at
		 FROM app_deployments WHERE id = ?`, id,
	).Scan(&d.ID, &d.AppID, &d.Version, &d.Status, &d.Log, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("app: find deployment: %w", err)
	}
	return d, nil
}

// ---------------------------------------------------------------------------
// Env Vars
// ---------------------------------------------------------------------------

// UpsertEnvVar inserts or updates an environment variable.
func (r *Repository) UpsertEnvVar(appID, key, encryptedValue string) error {
	_, err := r.db.Exec(
		`INSERT INTO app_env_vars (id, app_id, key, value, created_at, updated_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, datetime('now'), datetime('now'))
		 ON CONFLICT(app_id, key) DO UPDATE SET value = excluded.value, updated_at = datetime('now')`,
		appID, key, encryptedValue,
	)
	return err
}

// DeleteEnvVar removes a single environment variable by key.
func (r *Repository) DeleteEnvVar(appID, key string) error {
	res, err := r.db.Exec(
		`DELETE FROM app_env_vars WHERE app_id = ? AND key = ?`, appID, key,
	)
	if err != nil {
		return fmt.Errorf("app: delete env var: %w", err)
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("app: env var not found")
	}
	return nil
}

// ListEnvVars returns all env var keys (values are redacted) for an app.
func (r *Repository) ListEnvVars(appID string) ([]domain.AppEnvVar, error) {
	vars, err := r.ListEnvVarsWithValues(appID)
	if err != nil {
		return nil, err
	}
	for i := range vars {
		vars[i].Value = ""
	}
	return vars, nil
}

// ListEnvVarsWithValues returns all env vars for internal runtime use.
func (r *Repository) ListEnvVarsWithValues(appID string) ([]domain.AppEnvVar, error) {
	rows, err := r.db.Query(
		`SELECT id, app_id, key, value, created_at, updated_at
		 FROM app_env_vars WHERE app_id = ? ORDER BY key`, appID,
	)
	if err != nil {
		return nil, fmt.Errorf("app: list env vars: %w", err)
	}
	defer rows.Close()

	var vars []domain.AppEnvVar
	for rows.Next() {
		var v domain.AppEnvVar
		if err := rows.Scan(&v.ID, &v.AppID, &v.Key, &v.Value, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, fmt.Errorf("app: list env vars scan: %w", err)
		}
		vars = append(vars, v)
	}
	return vars, nil
}

// nullable returns a nil interface{} for empty strings so the SQL driver
// stores them as NULL instead of "".
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// PrimaryDomainURL returns the verified public base URL for an app, preferring
// the bound domain and falling back to the legacy apps.domain_id link.
func (r *Repository) PrimaryDomainURL(appID string) string {
	var name string
	var tls int
	err := r.db.QueryRow(`
		SELECT d.name, d.tls_enabled FROM domains d
		LEFT JOIN domain_bindings b ON b.domain_id = d.id
		WHERE b.app_id = ? OR d.id = (SELECT domain_id FROM apps WHERE id = ?)
		ORDER BY CASE d.status WHEN 'verified' THEN 0 ELSE 1 END, d.created_at
		LIMIT 1`, appID, appID).Scan(&name, &tls)
	if err != nil || strings.TrimSpace(name) == "" {
		return ""
	}
	scheme := "http"
	if tls != 0 {
		scheme = "https"
	}
	return scheme + "://" + strings.TrimSpace(name)
}
