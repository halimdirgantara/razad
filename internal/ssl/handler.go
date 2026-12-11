package ssl

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes SSL/certbot endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates an SSL HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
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

// Issue handles POST /api/v1/ssl/issue.
func (h *Handler) Issue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	cert, err := h.svc.Issue(r.Context(), userID, req)
	if err != nil {
		code := "issue_failed"
		status := http.StatusBadRequest
		switch {
		case strings.Contains(err.Error(), "certbot binary"):
			status = http.StatusServiceUnavailable
			code = "certbot_unavailable"
		}
		api.WriteError(w, status, code, err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, cert)
}

// Renew handles POST /api/v1/ssl/renew.
func (h *Handler) Renew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	var body struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	cert, err := h.svc.Renew(r.Context(), userID, body.Domain)
	if err != nil {
		api.WriteError(w, http.StatusBadGateway, "renew_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, cert)
}

// List handles GET /api/v1/ssl/certificates.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	certs, err := h.svc.List()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	if certs == nil {
		certs = []Certificate{}
	}
	api.WriteJSON(w, http.StatusOK, certs)
}

// Get handles GET /api/v1/ssl/certificates/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/ssl/certificates/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing certificate id")
		return
	}
	cert, err := h.svc.Get(id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "certificate not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, cert)
}

// Status handles GET /api/v1/ssl/certificates/{id}/status.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/ssl/certificates/")
	id = strings.TrimSuffix(id, "/status")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing certificate id")
		return
	}
	status, err := h.svc.Status(id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "certificate not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": status})
}
