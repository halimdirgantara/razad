package deployments

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/razad/razad/internal/app"
)

// AppAdapter adapts the app.Repository to the deployments.Repository
// interface, so deployments.Service can reuse the existing app repository
// without an import cycle.
type AppAdapter struct {
	repo *app.Repository
	apps *app.Service
}

// NewAppAdapter wraps an app.Repository and its service for use by
// deployments.Service. The service is what actually runs a rollback.
func NewAppAdapter(repo *app.Repository, apps *app.Service) *AppAdapter {
	return &AppAdapter{repo: repo, apps: apps}
}

// ListDeployments returns the deployment log for an app.
func (a *AppAdapter) ListDeployments(appID string) ([]DeploymentRow, error) {
	deps, err := a.repo.ListDeployments(appID)
	if err != nil {
		return nil, err
	}
	out := make([]DeploymentRow, 0, len(deps))
	for _, d := range deps {
		out = append(out, DeploymentRow{
			ID:        d.ID,
			AppID:     d.AppID,
			Version:   d.Version,
			Status:    d.Status,
			Log:       d.Log,
			CreatedAt: d.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			UpdatedAt: d.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	return out, nil
}

// RecentDeploymentsForUser returns the newest deployments for the user's apps.
func (a *AppAdapter) RecentDeploymentsForUser(userID string, limit int) ([]DeploymentRow, error) {
	deps, err := a.repo.RecentDeploymentsForUser(userID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]DeploymentRow, 0, len(deps))
	for _, d := range deps {
		out = append(out, DeploymentRow{
			ID:        d.ID,
			AppID:     d.AppID,
			AppName:   d.AppName,
			Version:   d.Version,
			Status:    d.Status,
			Log:       d.Log,
			CreatedAt: d.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			UpdatedAt: d.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	return out, nil
}

// AppVisibleToUser reports whether the user may see an app.
func (a *AppAdapter) AppVisibleToUser(userID, appID string) (bool, error) {
	return a.repo.AppVisibleToUser(userID, appID)
}

// FindDeploymentByID returns a single deployment by ID.
func (a *AppAdapter) FindDeploymentByID(id string) (*DeploymentRow, error) {
	dep, err := a.repo.FindDeploymentByID(id)
	if err != nil {
		return nil, err
	}
	return &DeploymentRow{
		ID:        dep.ID,
		AppID:     dep.AppID,
		Version:   dep.Version,
		Status:    dep.Status,
		Log:       dep.Log,
		CreatedAt: dep.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt: dep.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}, nil
}

// FindPriorSuccess returns the most recent successful deployment before
// the given deployment for an app. Returns nil if none.
func (a *AppAdapter) FindPriorSuccess(appID, beforeDeploymentID string) (*DeploymentRow, error) {
	all, err := a.repo.ListDeployments(appID)
	if err != nil {
		return nil, err
	}
	// ListDeployments is newest first. Only deployments older than the one
	// being rolled back are candidates; anything after it in the list is.
	idx := -1
	for i, d := range all {
		if d.ID == beforeDeploymentID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, nil
	}
	for _, d := range all[idx+1:] {
		if d.Status != "success" {
			continue
		}
		row := DeploymentRow{
			ID:        d.ID,
			AppID:     d.AppID,
			Version:   d.Version,
			Status:    d.Status,
			Log:       d.Log,
			CreatedAt: d.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			UpdatedAt: d.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
		}
		return &row, nil
	}
	return nil, nil
}

// TriggerRedeploy creates the deployment row and starts the real pipeline in
// the background, so the caller can answer 202 without waiting for a build.
func (a *AppAdapter) TriggerRedeploy(ctx context.Context, userID, appID, version string) (string, error) {
	dep, err := a.repo.CreateDeployment(appID, version)
	if err != nil {
		return "", fmt.Errorf("deployment: create: %w", err)
	}

	go func() {
		// Build berjalan tanpa permintaan HTTP asal, jadi ia butuh batas sendiri.
		runCtx, batal := context.WithTimeout(context.Background(), 15*time.Minute)
		defer batal()
		if _, err := a.apps.RollbackDeploy(runCtx, userID, appID, dep.ID, version); err != nil {
			slog.Warn("deployment: rollback pipeline failed", "app", appID, "deployment", dep.ID, "error", err)
		}
	}()

	return dep.ID, nil
}
