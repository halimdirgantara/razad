package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/razad/razad/internal/auth"
)

func TestDeploymentsHandlerReturnsRecentDeployments(t *testing.T) {
	svc := setupTestService(t)
	h := NewHandler(svc)

	created, err := svc.Create(testUserID, "", CreateAppRequest{
		Name:      "detail-test",
		ProjectID: testProjectID,
		Runtime:   "node",
		StartCmd:  "sleep 2",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if _, err := svc.Deploy(context.Background(), testUserID, created.ID); err != nil {
		t.Fatalf("Deploy failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/"+created.ID+"/deployments", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, testUserID))
	rr := httptest.NewRecorder()

	h.Deployments(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}

	var body []map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("expected deployments in response")
	}
	if body[0]["app_id"] != created.ID {
		t.Fatalf("expected app_id %s, got %v", created.ID, body[0]["app_id"])
	}
}

func TestUpdateHandlerPatchesApp(t *testing.T) {
	svc := setupTestService(t)
	h := NewHandler(svc)
	created, err := svc.Create(testUserID, "", CreateAppRequest{Name: "lama", ProjectID: testProjectID, Runtime: "node"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	body := strings.NewReader(`{"name":"baru","runtime":"go","start_cmd":"go run ."}`)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/apps/"+created.ID, body)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, testUserID))
	rr := httptest.NewRecorder()

	h.Update(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	var got map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["name"] != "baru" || got["runtime"] != "go" {
		t.Fatalf("unexpected body: %v", got)
	}
}

func TestUpdateHandlerValidationAndNotFound(t *testing.T) {
	svc := setupTestService(t)
	h := NewHandler(svc)
	created, _ := svc.Create(testUserID, "", CreateAppRequest{Name: "app", ProjectID: testProjectID, Runtime: "node"})

	cases := []struct {
		name   string
		user   string
		body   string
		status int
	}{
		{"invalid runtime", testUserID, `{"runtime":"cobol"}`, http.StatusBadRequest},
		{"empty body field", testUserID, `{"name":"  "}`, http.StatusBadRequest},
		{"foreign app", otherUserID, `{"name":"x"}`, http.StatusNotFound},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/apps/"+created.ID, strings.NewReader(tc.body))
		req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, tc.user))
		rr := httptest.NewRecorder()
		h.Update(rr, req)
		if rr.Code != tc.status {
			t.Errorf("%s: status = %d, want %d (%s)", tc.name, rr.Code, tc.status, rr.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/apps/"+created.ID, strings.NewReader(`{}`))
	rr := httptest.NewRecorder()
	h.Update(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated status = %d, want 401", rr.Code)
	}
}
