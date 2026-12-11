package deployments

import (
	"context"
	"fmt"

	"github.com/razad/razad/internal/app"
)

// AppAdapter adapts the app.Repository to the deployments.Repository
// interface, so deployments.Service can reuse the existing app repository
// without an import cycle.
type AppAdapter struct {
	repo *app.Repository
}

// NewAppAdapter wraps an app.Repository for use by deployments.Service.
func NewAppAdapter(repo *app.Repository) *AppAdapter {
	return &AppAdapter{repo: repo}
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

// TriggerRedeploy creates a new deployment row with the given version. The
// actual deploy pipeline runs asynchronously in the app service.
func (a *AppAdapter) TriggerRedeploy(ctx context.Context, appID, version string) (string, error) {
	dep, err := a.repo.CreateDeployment(appID, version)
	if err != nil {
		return "", fmt.Errorf("deployment: create: %w", err)
	}
	return dep.ID, nil
}
