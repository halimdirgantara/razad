package projects

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes project endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a project HTTP handler.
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

// List handles GET /api/v1/projects.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	projects, err := h.svc.List(auth.GetUserID(r), orgID)
	if err != nil {
		api.WriteError(w, http.StatusForbidden, "list_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, projects)
}

// Create handles POST /api/v1/projects.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	var req CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	p, err := h.svc.Create(r.Context(), auth.GetUserID(r), orgID, req.Name, req.Slug)
	if err != nil {
		status := http.StatusBadRequest
		code := "create_failed"
		switch err {
		case ErrInvalidName, ErrInvalidSlug:
			code = "validation_error"
		case ErrAlreadyExists:
			code = "already_exists"
		}
		api.WriteError(w, status, code, err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, p)
}

// Get handles GET /api/v1/projects/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/projects/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing project id")
		return
	}
	p, err := h.svc.Get(auth.GetUserID(r), id)
	if err != nil {
		api.WriteError(w, http.StatusForbidden, "not_found", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, p)
}

// Update handles PATCH /api/v1/projects/{id}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use PATCH")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/projects/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing project id")
		return
	}
	var req UpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	p, err := h.svc.Update(r.Context(), auth.GetUserID(r), id, req.Name, req.Slug)
	if err != nil {
		status := http.StatusBadRequest
		code := "update_failed"
		switch err {
		case ErrInvalidName, ErrInvalidSlug:
			code = "validation_error"
		case ErrAccessDenied:
			code = "forbidden"
			status = http.StatusForbidden
		case ErrNotFound:
			code = "not_found"
			status = http.StatusNotFound
		}
		api.WriteError(w, status, code, err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, p)
}

// Delete handles DELETE /api/v1/projects/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use DELETE")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/projects/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing project id")
		return
	}
	if err := h.svc.Delete(r.Context(), auth.GetUserID(r), id); err != nil {
		api.WriteError(w, http.StatusForbidden, "delete_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
