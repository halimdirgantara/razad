package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/domain"
	"github.com/razad/razad/internal/policies"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes app-related HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates an app HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// ListAll handles GET /api/v1/apps.
func (h *Handler) ListAll(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	apps, err := h.svc.ListAll(userID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", "could not list apps")
		return
	}

	if apps == nil {
		apps = []domain.App{}
	}

	api.WriteJSON(w, http.StatusOK, apps)
}

// Create handles POST /api/v1/apps.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	var req CreateAppRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}

	app, err := h.svc.Create(userID, requestctx.OrgID(r.Context()), req)
	if err != nil {
		api.WriteError(w, http.StatusForbidden, "create_failed", err.Error())
		return
	}

	api.WriteJSON(w, http.StatusCreated, app)
}

// Get handles GET /api/v1/apps/{id}.
// Supports path matching by checking the last path segment.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	app, err := h.svc.Get(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "app not found")
		return
	}

	api.WriteJSON(w, http.StatusOK, app)
}

// List handles GET /api/v1/projects/{projectId}/apps.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	projectID := extractProjectID(r.URL.Path)
	if projectID == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing project id")
		return
	}

	apps, err := h.svc.ListByProject(userID, projectID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", "could not list apps")
		return
	}

	if apps == nil {
		apps = []domain.App{}
	}

	api.WriteJSON(w, http.StatusOK, apps)
}

// Deploy handles POST /api/v1/apps/{id}/deploy.
func (h *Handler) Deploy(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	app, err := h.svc.Deploy(r.Context(), userID, id)
	if err != nil {
		tulisGalatMulai(w, "deploy_failed", err)
		return
	}

	api.WriteJSON(w, http.StatusOK, app)
}

// Stop handles POST /api/v1/apps/{id}/stop.
func (h *Handler) Stop(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	app, err := h.svc.Stop(r.Context(), userID, id)
	if err != nil {
		api.WriteError(w, http.StatusForbidden, "stop_failed", err.Error())
		return
	}

	api.WriteJSON(w, http.StatusOK, app)
}

// Restart handles POST /api/v1/apps/{id}/restart.
func (h *Handler) Restart(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	app, err := h.svc.Restart(r.Context(), userID, id)
	if err != nil {
		tulisGalatMulai(w, "restart_failed", err)
		return
	}

	api.WriteJSON(w, http.StatusOK, app)
}

// Update handles PATCH /api/v1/apps/{id}. Only the fields present in the body
// change; everything else keeps its current value.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use PATCH")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}
	var req UpdateAppRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	app, err := h.svc.Update(r.Context(), userID, id, req)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			api.WriteError(w, http.StatusNotFound, "not_found", "app not found")
		case errors.Is(err, ErrInvalidName), errors.Is(err, ErrInvalidRuntime), errors.Is(err, ErrInvalidGitURL):
			api.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		default:
			api.WriteError(w, http.StatusInternalServerError, "update_failed", "could not update the app")
		}
		return
	}
	api.WriteJSON(w, http.StatusOK, app)
}

// Delete handles DELETE /api/v1/apps/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	if err := h.svc.Delete(r.Context(), userID, id); err != nil {
		api.WriteError(w, http.StatusForbidden, "delete_failed", err.Error())
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// Deployments handles GET /api/v1/apps/{id}/deployments.
func (h *Handler) Deployments(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	deployments, err := h.svc.ListDeployments(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusForbidden, "deployments_failed", err.Error())
		return
	}

	if deployments == nil {
		deployments = []domain.AppDeployment{}
	}

	api.WriteJSON(w, http.StatusOK, deployments)
}

// Logs handles GET /api/v1/apps/{id}/logs?lines=200 and returns the tail of the
// process log file, so a page opened after the app started is not empty.
func (h *Handler) Logs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	baris := 200
	if v := r.URL.Query().Get("lines"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			baris = n
		}
	}
	out, err := h.svc.Logs(userID, id, baris)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "app not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"lines": out})
}

// Env handles GET/PUT /api/v1/apps/{id}/env.
func (h *Handler) Env(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := extractID(r.URL.Path, "/api/v1/apps/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}

	switch r.Method {
	case http.MethodGet:
		vars, err := h.svc.GetEnvVarKeys(userID, id)
		if err != nil {
			api.WriteError(w, http.StatusForbidden, "env_failed", err.Error())
			return
		}
		api.WriteJSON(w, http.StatusOK, vars)

	case http.MethodPut:
		var inputs []EnvVarInput
		if err := json.NewDecoder(r.Body).Decode(&inputs); err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
			return
		}
		if err := h.svc.SetEnvVars(userID, id, inputs); err != nil {
			api.WriteError(w, http.StatusForbidden, "env_failed", err.Error())
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "saved"})

	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or PUT")
	}
}

// EnvKey handles DELETE /api/v1/apps/{id}/env/{key}.
func (h *Handler) EnvKey(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/apps/"), "/")
	if len(parts) < 3 || parts[1] != "env" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "expected /api/v1/apps/{id}/env/{key}")
		return
	}
	id := parts[0]
	key := parts[2]
	switch r.Method {
	case http.MethodDelete:
		if err := h.svc.DeleteEnvVar(userID, id, key); err != nil {
			api.WriteError(w, http.StatusForbidden, "env_delete_failed", err.Error())
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	case http.MethodPut:
		var body struct {
			Value string `json:"value"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
			return
		}
		if err := h.svc.SetEnvVars(userID, id, []EnvVarInput{{Key: key, Value: body.Value}}); err != nil {
			api.WriteError(w, http.StatusForbidden, "env_put_failed", err.Error())
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "saved", "key": key})
	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use PUT or DELETE")
	}
}

// Upload handles POST /api/v1/apps/{id}/upload — accepts a tar.gz or zip
// archive as multipart/form-data with field name "archive".
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/apps/")
	id = strings.TrimSuffix(id, "/upload")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}
	// A multipart request can wrap the archive in overhead; leave 1 MiB for
	// that while MaxUploadBytes remains the archive cap checked by the service.
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_form", err.Error())
		return
	}
	file, header, err := r.FormFile("archive")
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "missing_archive", "expected 'archive' form field")
		return
	}
	defer file.Close()

	app, err := h.svc.UploadSource(userID, id, header.Filename, file, header.Size)
	if err != nil {
		code := "upload_failed"
		status := http.StatusBadRequest
		switch {
		case err == ErrNotFound:
			status = http.StatusNotFound
			code = "not_found"
		case strings.Contains(err.Error(), "too large"):
			status = http.StatusRequestEntityTooLarge
		case errors.Is(err, ErrUploadGitApp):
			status = http.StatusConflict
			code = "upload_git_app"
		}
		api.WriteError(w, status, code, err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, app)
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

func extractProjectID(path string) string {
	// Extract project ID from /api/v1/projects/{id}/apps
	parts := strings.Split(path, "/")
	if len(parts) < 6 {
		return ""
	}
	// /api/v1/projects/{id}/apps
	if parts[1] == "api" && parts[2] == "v1" && parts[3] == "projects" {
		return parts[4]
	}
	return ""
}

// tulisGalatMulai maps a refused start to policy_denied so the panel can say
// why instead of showing a generic failure.
func tulisGalatMulai(w http.ResponseWriter, code string, err error) {
	switch {
	case errors.Is(err, policies.ErrDeployDisabled),
		errors.Is(err, policies.ErrRuntimeNotAllowed),
		errors.Is(err, policies.ErrTooManyApps):
		api.WriteError(w, http.StatusForbidden, "policy_denied", err.Error())
	default:
		api.WriteError(w, http.StatusForbidden, code, err.Error())
	}
}
