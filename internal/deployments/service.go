// Package deployments provides deployment lifecycle operations on top of the
// app deployment log: listing, fetching a single deployment, and rolling
// back to a prior successful version.
//
// This module is intentionally thin — it delegates the actual rollback work
// (re-running the deploy pipeline) to the app service.
package deployments

import (
	"context"
	"errors"
	"fmt"

	"github.com/razad/razad/internal/audit"
)

var (
	ErrNotFound     = errors.New("deployment: not found")
	ErrNoPriorBuild = errors.New("deployment: no prior successful deployment to roll back to")
	ErrSameVersion  = errors.New("deployment: requested rollback to current version")
)

// DeploymentSummary is the wire representation of an app deployment.
type DeploymentSummary struct {
	ID        string `json:"id"`
	AppID     string `json:"app_id"`
	AppName   string `json:"app_name,omitempty"`
	Version   string `json:"version"`
	Status    string `json:"status"`
	Log       string `json:"log,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// RollbackRequest is the payload for a rollback operation.
type RollbackRequest struct {
	TargetDeploymentID string `json:"target_deployment_id"`
}

// Service handles deployment-level operations.
type Service struct {
	repo    Repository
	auditor *audit.Service
}

// Repository is the minimal interface the deployments service needs from
// the app repository. It avoids an import cycle with internal/app.
type Repository interface {
	// ListDeployments returns all deployments for an app.
	ListDeployments(appID string) ([]DeploymentRow, error)
	// FindDeploymentByID returns a single deployment.
	FindDeploymentByID(id string) (*DeploymentRow, error)
	// FindPriorSuccess returns the most recent successful deployment
	// before the given deployment for an app. Returns nil if none.
	FindPriorSuccess(appID, beforeDeploymentID string) (*DeploymentRow, error)
	// TriggerRedeploy starts a new deployment using a previous version's
	// artifact. Returns the new deployment's ID.
	TriggerRedeploy(ctx context.Context, userID, appID, version string) (string, error)
	// RecentDeploymentsForUser returns the newest deployments across the
	// apps the user can see.
	RecentDeploymentsForUser(userID string, limit int) ([]DeploymentRow, error)
	// AppVisibleToUser reports whether the user may see an app.
	AppVisibleToUser(userID, appID string) (bool, error)
}

// DeploymentRow is the minimal deployment shape used by the service. It is
// satisfied by app.AppDeployment so we don't have to import it directly.
type DeploymentRow struct {
	ID        string
	AppID     string
	AppName   string
	Version   string
	Status    string
	Log       string
	CreatedAt string
	UpdatedAt string
}

// NewService creates a deployments service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// SetAuditor attaches an audit recorder.
func (s *Service) SetAuditor(a *audit.Service) { s.auditor = a }

func (s *Service) record(ctx context.Context, actorID, action, entityType, entityID string, metadata map[string]any) {
	if s.auditor == nil {
		return
	}
	_ = s.auditor.Record(ctx, actorID, action, entityType, entityID, metadata)
}

// ListRecent returns the newest deployments across every app the user sees.
func (s *Service) ListRecent(userID string) ([]DeploymentSummary, error) {
	rows, err := s.repo.RecentDeploymentsForUser(userID, 50)
	if err != nil {
		return nil, fmt.Errorf("deployment: list recent: %w", err)
	}
	out := make([]DeploymentSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, toSummary(r))
	}
	return out, nil
}

// ListForApp returns the deployment history for an app the user can access.
func (s *Service) ListForApp(userID, appID string) ([]DeploymentSummary, error) {
	if err := s.pastikanAkses(userID, appID); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListDeployments(appID)
	if err != nil {
		return nil, fmt.Errorf("deployment: list: %w", err)
	}
	out := make([]DeploymentSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, toSummary(r))
	}
	return out, nil
}

// Get returns a single deployment by ID, if the user can see its app.
func (s *Service) Get(userID, id string) (*DeploymentSummary, error) {
	row, err := s.repo.FindDeploymentByID(id)
	if err != nil {
		return nil, ErrNotFound
	}
	if err := s.pastikanAkses(userID, row.AppID); err != nil {
		return nil, err
	}
	summary := toSummary(*row)
	return &summary, nil
}

// RollbackTo triggers a rollback to the deployment identified by
// targetDeploymentID. The actual redeploy is delegated to the repository
// implementation (which knows how to fetch source/version).
func (s *Service) RollbackTo(ctx context.Context, userID, targetDeploymentID string) (string, error) {
	target, err := s.repo.FindDeploymentByID(targetDeploymentID)
	if err != nil {
		return "", ErrNotFound
	}
	if err := s.pastikanAkses(userID, target.AppID); err != nil {
		return "", err
	}
	if target.Status != "success" {
		return "", fmt.Errorf("deployment: cannot roll back to a non-successful deployment (status=%s)", target.Status)
	}
	newID, err := s.repo.TriggerRedeploy(ctx, userID, target.AppID, target.Version)
	if err != nil {
		return "", fmt.Errorf("deployment: redeploy failed: %w", err)
	}
	s.record(ctx, userID, "deployment.rollback", "deployment", newID, map[string]any{
		"app_id": target.AppID, "rolled_back_to": target.Version, "source_deployment_id": targetDeploymentID,
	})
	return newID, nil
}

// RollbackToPrior rolls back to the most recent successful deployment before
// the latest one (or before a specified deployment).
func (s *Service) RollbackToPrior(ctx context.Context, userID, appID, beforeDeploymentID string) (string, error) {
	prior, err := s.repo.FindPriorSuccess(appID, beforeDeploymentID)
	if err != nil {
		return "", err
	}
	if prior == nil {
		return "", ErrNoPriorBuild
	}
	newID, err := s.repo.TriggerRedeploy(ctx, userID, appID, prior.Version)
	if err != nil {
		return "", fmt.Errorf("deployment: redeploy failed: %w", err)
	}
	s.record(ctx, userID, "deployment.rollback", "deployment", newID, map[string]any{
		"app_id": appID, "rolled_back_to": prior.Version, "source_deployment_id": prior.ID,
	})
	return newID, nil
}

// RedeployLatest triggers a fresh deployment of the latest known version
// (re-runs the deploy pipeline without changing the version).
func (s *Service) RedeployLatest(ctx context.Context, userID, appID, version string) (string, error) {
	if version == "" {
		version = "latest"
	}
	newID, err := s.repo.TriggerRedeploy(ctx, userID, appID, version)
	if err != nil {
		return "", fmt.Errorf("deployment: redeploy failed: %w", err)
	}
	s.record(ctx, userID, "deployment.redeploy", "deployment", newID, map[string]any{
		"app_id": appID, "version": version,
	})
	return newID, nil
}

// pastikanAkses menolak akses ke app milik org lain tanpa membocorkan
// keberadaannya: keduanya dijawab sebagai not found.
func (s *Service) pastikanAkses(userID, appID string) error {
	ok, err := s.repo.AppVisibleToUser(userID, appID)
	if err != nil {
		return fmt.Errorf("deployment: check access: %w", err)
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

func toSummary(r DeploymentRow) DeploymentSummary {
	return DeploymentSummary{
		ID:        r.ID,
		AppID:     r.AppID,
		AppName:   r.AppName,
		Version:   r.Version,
		Status:    r.Status,
		Log:       r.Log,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}
