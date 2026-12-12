package org

import (
	"database/sql"
	"fmt"
)

// Personal workspace naming. The ids are derived from the user id so the
// inserts are idempotent: a second call (from the app or project service)
// finds the same rows instead of creating duplicates.
const (
	personalOrgName     = "Personal Workspace"
	personalProjectName = "Default Project"
)

// EnsurePersonal creates the caller's personal workspace — organization,
// admin membership, and a default project — and returns the organization and
// project ids. Registration deliberately does not create these rows, so the
// first action that needs a workspace (creating a project or an app) calls
// this and continues with the returned organization.
func EnsurePersonal(db *sql.DB, userID string) (orgID, projectID string, err error) {
	if userID == "" {
		return "", "", fmt.Errorf("org: ensure personal workspace: empty user id")
	}
	orgID = "org-" + userID
	projectID = "project-" + userID
	memberID := "member-" + userID

	slugSuffix := userID
	if len(slugSuffix) > 12 {
		slugSuffix = slugSuffix[:12]
	}

	tx, err := db.Begin()
	if err != nil {
		return "", "", fmt.Errorf("org: begin ensure workspace: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		`INSERT OR IGNORE INTO organizations (id, name, slug, owner_user_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, datetime('now'), datetime('now'))`,
		orgID, personalOrgName, "personal-"+slugSuffix, userID,
	); err != nil {
		return "", "", fmt.Errorf("org: ensure organization: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT OR IGNORE INTO organization_members (id, organization_id, user_id, role, created_at)
		 VALUES (?, ?, ?, 'admin', datetime('now'))`,
		memberID, orgID, userID,
	); err != nil {
		return "", "", fmt.Errorf("org: ensure membership: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT OR IGNORE INTO projects (id, organization_id, name, slug, created_at, updated_at)
		 VALUES (?, ?, ?, 'default', datetime('now'), datetime('now'))`,
		projectID, orgID, personalProjectName,
	); err != nil {
		return "", "", fmt.Errorf("org: ensure project: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", "", fmt.Errorf("org: commit ensure workspace: %w", err)
	}
	return orgID, projectID, nil
}
