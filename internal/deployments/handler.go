package deployments

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes deployment endpoints.
type Handler struct {
	svc    *Service
	policy PolicyGuard
}

// PolicyGuard is the organization check consulted before a rollback or
// redeploy. The policies service implements it.
type PolicyGuard interface {
	DeployDisabled(orgID string) error
}

// SetPolicies installs the organization guard.
func (h *Handler) SetPolicies(g PolicyGuard) { h.policy = g }

// izinMulai refuses the action when the organization has paused deploys.
func (h *Handler) izinMulai(w http.ResponseWriter, r *http.Request) bool {
	if h.policy == nil {
		return true
	}
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		return true
	}
	if err := h.policy.DeployDisabled(orgID); err != nil {
		api.WriteError(w, http.StatusForbidden, "policy_denied", err.Error())
		return false
	}
	return true
}

// NewHandler creates a deployments HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func extractID(path, prefix string) string {
	rest := strings.TrimPrefix(path, prefix)
	if rest == path || rest == "" {
		return ""
	}
	parts := strings.Split(rest, "/")
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

// List handles GET /api/v1/deployments?app_id={id}.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	appID := r.URL.Query().Get("app_id")

	var out []DeploymentSummary
	var err error
	if appID == "" {
		out, err = h.svc.ListRecent(userID)
	} else {
		out, err = h.svc.ListForApp(userID, appID)
	}
	if errors.Is(err, ErrNotFound) {
		api.WriteError(w, http.StatusNotFound, "not_found", "app not found")
		return
	}
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// Get handles GET /api/v1/deployments/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/deployments/")
	id = strings.TrimSuffix(id, "/rollback")
	id = strings.TrimSuffix(id, "/redeploy")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing deployment id")
		return
	}
	dep, err := h.svc.Get(auth.GetUserID(r), id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "deployment not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, dep)
}

// Rollback handles POST /api/v1/deployments/{id}/rollback.
func (h *Handler) Rollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	if !h.izinMulai(w, r) {
		return
	}
	id := extractID(r.URL.Path, "/api/v1/deployments/")
	id = strings.TrimSuffix(id, "/rollback")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing deployment id")
		return
	}
	newID, err := h.svc.RollbackTo(r.Context(), userID, id)
	if err != nil {
		status := http.StatusBadRequest
		switch err {
		case ErrNotFound:
			status = http.StatusNotFound
		}
		api.WriteError(w, status, "rollback_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusAccepted, map[string]string{
		"status":         "rollback_queued",
		"new_deployment": newID,
		"target_version": id,
	})
}

// Redeploy handles POST /api/v1/apps/{id}/redeploy — re-runs the deploy
// pipeline for an app using its latest known version.
func (h *Handler) Redeploy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	if !h.izinMulai(w, r) {
		return
	}
	id := extractID(r.URL.Path, "/api/v1/apps/")
	id = strings.TrimSuffix(id, "/redeploy")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}
	var body struct {
		Version string `json:"version"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body) // optional body
	newID, err := h.svc.RedeployLatest(r.Context(), userID, id, body.Version)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "redeploy_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusAccepted, map[string]string{
		"status":         "redeploy_queued",
		"new_deployment": newID,
	})
}
