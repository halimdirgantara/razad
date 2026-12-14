package domains

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes domain endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a domain HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) userID(r *http.Request) string {
	return requestctx.UserID(r.Context())
}

// orgIDForUser reads the org from request context (set by auth middleware).
func orgIDForUser(r *http.Request) string {
	return requestctx.OrgID(r.Context())
}

func extractID(path, prefix string) string {
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	id := strings.TrimPrefix(path, prefix)
	if i := strings.IndexByte(id, '/'); i >= 0 {
		id = id[:i]
	}
	return id
}

// List handles GET /api/v1/domains.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	orgID := orgIDForUser(r)
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	domains, err := h.svc.List(h.userID(r), orgID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, domains)
}

// Create handles POST /api/v1/domains.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	orgID := orgIDForUser(r)
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	var req CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	d, err := h.svc.Create(r.Context(), h.userID(r), orgID, req.Name, req.TargetPort, req.TLSEnabled)
	if err != nil {
		status := http.StatusBadRequest
		code := "create_failed"
		switch err {
		case ErrInvalidName:
			code = "invalid_name"
		case ErrAlreadyExists:
			code = "already_exists"
		}
		api.WriteError(w, status, code, err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, d)
}

// Get handles GET /api/v1/domains/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/domains/")
	id = strings.TrimSuffix(id, "/bindings")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing domain id")
		return
	}
	dwb, err := h.svc.GetWithBindings(h.userID(r), orgIDForUser(r), id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "domain not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, dwb)
}

// Verify handles POST /api/v1/domains/{id}/verify.
func (h *Handler) Verify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/domains/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing domain id")
		return
	}
	d, err := h.svc.Verify(r.Context(), h.userID(r), orgIDForUser(r), id)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "verification_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, d)
}

// Update handles PATCH /api/v1/domains/{id}.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use PATCH")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/domains/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing domain id")
		return
	}
	var req UpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	d, err := h.svc.Update(r.Context(), h.userID(r), orgIDForUser(r), id, req.TargetPort, req.TLSEnabled)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, d)
}

// Delete handles DELETE /api/v1/domains/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use DELETE")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/domains/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing domain id")
		return
	}
	if err := h.svc.Delete(r.Context(), h.userID(r), orgIDForUser(r), id); err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// Bind handles POST /api/v1/domains/{id}/bind.
func (h *Handler) Bind(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/domains/")
	id = strings.TrimSuffix(id, "/bind")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing domain id")
		return
	}
	var req BindRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	b, err := h.svc.Bind(r.Context(), h.userID(r), orgIDForUser(r), id, req.AppID, req.Port, req.PathPrefix)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "bind_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, b)
}

// Unbind handles POST /api/v1/domains/{id}/unbind.
func (h *Handler) Unbind(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/domains/")
	id = strings.TrimSuffix(id, "/unbind")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing domain id")
		return
	}
	var req BindRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if err := h.svc.Unbind(r.Context(), h.userID(r), orgIDForUser(r), id, req.AppID); err != nil {
		api.WriteError(w, http.StatusBadRequest, "unbind_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "unbound"})
}
