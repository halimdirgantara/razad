package deployments

import (
	"context"
	"errors"
	"testing"
)

type fakeRepo struct {
	deployments  []DeploymentRow
	createCalled int
	lastVersion  string
	lastAppID    string
	tersembunyi  map[string]bool
}

func (f *fakeRepo) AppVisibleToUser(userID, appID string) (bool, error) {
	return !f.tersembunyi[userID+"|"+appID], nil
}

func (f *fakeRepo) RecentDeploymentsForUser(userID string, limit int) ([]DeploymentRow, error) {
	out := append([]DeploymentRow(nil), f.deployments...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeRepo) ListDeployments(appID string) ([]DeploymentRow, error) {
	var out []DeploymentRow
	for _, d := range f.deployments {
		if d.AppID == appID {
			out = append(out, d)
		}
	}
	// Return in descending order (newest first) to match real repo behavior.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (f *fakeRepo) FindDeploymentByID(id string) (*DeploymentRow, error) {
	for i := range f.deployments {
		if f.deployments[i].ID == id {
			d := f.deployments[i]
			return &d, nil
		}
	}
	return nil, errors.New("not found")
}

func (f *fakeRepo) FindPriorSuccess(appID, beforeDeploymentID string) (*DeploymentRow, error) {
	// Fixtures are declared oldest → newest, so walk backwards from the
	// deployment being rolled back, the way the real repo reads them
	// (ORDER BY created_at DESC).
	idx := -1
	for i, d := range f.deployments {
		if d.ID == beforeDeploymentID {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return nil, nil
	}
	for i := idx - 1; i >= 0; i-- {
		d := f.deployments[i]
		if d.AppID == appID && d.Status == "success" {
			return &d, nil
		}
	}
	return nil, nil
}

func (f *fakeRepo) TriggerRedeploy(ctx context.Context, userID, appID, version string) (string, error) {
	f.createCalled++
	f.lastAppID = appID
	f.lastVersion = version
	return "new-deploy-id", nil
}

func TestListForApp(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{
			{ID: "d1", AppID: "app-1", Status: "success", Version: "v1"},
			{ID: "d2", AppID: "app-1", Status: "failed", Version: "v2"},
			{ID: "d3", AppID: "app-2", Status: "success", Version: "v1"},
		},
	}
	svc := NewService(repo)
	out, err := svc.ListForApp("u-1", "app-1")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(out) != 2 {
		t.Errorf("expected 2, got %d", len(out))
	}
}

func TestGet(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{{ID: "d1", AppID: "app-1", Status: "success", Version: "v1"}},
	}
	svc := NewService(repo)
	dep, err := svc.Get("u-1", "d1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if dep.ID != "d1" {
		t.Errorf("got %s", dep.ID)
	}

	if _, err := svc.Get("u-1", "missing"); err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestRollbackToSuccess(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{{ID: "d1", AppID: "app-1", Status: "success", Version: "v1"}},
	}
	svc := NewService(repo)
	newID, err := svc.RollbackTo(context.Background(), "u-1", "d1")
	if err != nil {
		t.Fatalf("RollbackTo: %v", err)
	}
	if newID != "new-deploy-id" {
		t.Errorf("newID: %s", newID)
	}
	if repo.lastVersion != "v1" {
		t.Errorf("version: %s", repo.lastVersion)
	}
}

func TestRollbackToNonSuccess(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{{ID: "d1", AppID: "app-1", Status: "failed", Version: "v1"}},
	}
	svc := NewService(repo)
	if _, err := svc.RollbackTo(context.Background(), "u-1", "d1"); err == nil {
		t.Error("expected error rolling back to failed deployment")
	}
}

func TestRollbackToPrior(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{
			{ID: "d1", AppID: "app-1", Status: "success", Version: "v1"},
			{ID: "d2", AppID: "app-1", Status: "failed", Version: "v2"},
			{ID: "d3", AppID: "app-1", Status: "success", Version: "v3"},
		},
	}
	svc := NewService(repo)
	// Rolling back from d3 (latest) should pick the prior success (d1)
	// since d2 is failed and skipped.
	newID, err := svc.RollbackToPrior(context.Background(), "u-1", "app-1", "d3")
	if err != nil {
		t.Fatalf("RollbackToPrior: %v", err)
	}
	if newID == "" {
		t.Error("expected new deployment id")
	}
	if repo.lastVersion != "v1" {
		t.Errorf("expected rollback to v1, got %s", repo.lastVersion)
	}
}

func TestRollbackToPriorNoBuild(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{{ID: "d1", AppID: "app-1", Status: "failed", Version: "v1"}},
	}
	svc := NewService(repo)
	if _, err := svc.RollbackToPrior(context.Background(), "u-1", "app-1", "d1"); err != ErrNoPriorBuild {
		t.Errorf("expected ErrNoPriorBuild, got %v", err)
	}
}

func TestRedeployLatest(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo)
	newID, err := svc.RedeployLatest(context.Background(), "u-1", "app-1", "v5")
	if err != nil {
		t.Fatalf("RedeployLatest: %v", err)
	}
	if newID != "new-deploy-id" {
		t.Errorf("newID: %s", newID)
	}
	if repo.lastVersion != "v5" {
		t.Errorf("version: %s", repo.lastVersion)
	}
}

func TestRedeployLatestDefaultVersion(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo)
	_, err := svc.RedeployLatest(context.Background(), "u-1", "app-1", "")
	if err != nil {
		t.Fatalf("RedeployLatest: %v", err)
	}
	if repo.lastVersion != "latest" {
		t.Errorf("expected default 'latest', got %s", repo.lastVersion)
	}
}

func TestToSummary(t *testing.T) {
	row := DeploymentRow{
		ID:        "d1",
		AppID:     "app-1",
		Version:   "v1",
		Status:    "success",
		Log:       "ok",
		CreatedAt: "2026-01-01T00:00:00Z",
		UpdatedAt: "2026-01-01T00:01:00Z",
	}
	s := toSummary(row)
	if s.ID != "d1" || s.Log != "ok" {
		t.Errorf("summary conversion wrong: %+v", s)
	}
}

func TestAksesAppLainDitolak(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{
			{ID: "d1", AppID: "app-1", Status: "success", Version: "v1"},
		},
		tersembunyi: map[string]bool{"u-lain|app-1": true},
	}
	svc := NewService(repo)

	if _, err := svc.ListForApp("u-lain", "app-1"); err != ErrNotFound {
		t.Errorf("ListForApp: dapat %v, mau ErrNotFound", err)
	}
	if _, err := svc.Get("u-lain", "d1"); err != ErrNotFound {
		t.Errorf("Get: dapat %v, mau ErrNotFound", err)
	}
	if _, err := svc.RollbackTo(context.Background(), "u-lain", "d1"); err != ErrNotFound {
		t.Errorf("RollbackTo: dapat %v, mau ErrNotFound", err)
	}

	if _, err := svc.ListForApp("u-pemilik", "app-1"); err != nil {
		t.Errorf("pemilik harus boleh: %v", err)
	}
}

func TestListRecent(t *testing.T) {
	repo := &fakeRepo{
		deployments: []DeploymentRow{
			{ID: "d1", AppID: "app-1", AppName: "Toko", Status: "success"},
			{ID: "d2", AppID: "app-2", AppName: "Blog", Status: "failed"},
		},
	}
	svc := NewService(repo)

	out, err := svc.ListRecent("u-1")
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("jumlah: %d", len(out))
	}
	if out[0].ID != "d2" || out[0].AppName != "Blog" {
		t.Errorf("urutan/nama salah: %+v", out[0])
	}
}
