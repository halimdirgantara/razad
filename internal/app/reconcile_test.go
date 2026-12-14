package app

import (
	"context"
	"testing"
)

func TestReconcileMarksMissingProcessStopped(t *testing.T) {
	svc := setupTestService(t)
	a, err := svc.Create(testUserID, testOrgID, CreateAppRequest{
		Name: "reconcile-probe", ProjectID: testProjectID, Runtime: "node", StartCmd: "node server.js",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := svc.repo.UpdateStatus(a.ID, "running"); err != nil {
		t.Fatal(err)
	}
	svc.Reconcile(context.Background())
	got, err := svc.repo.FindByIDForUser(testUserID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "stopped" {
		t.Fatalf("status = %q, want stopped", got.Status)
	}
}
