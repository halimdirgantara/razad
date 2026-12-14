package ssl

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes SSL/certbot endpoints.
type Handler struct {
	svc      *Service
	verifier DomainVerifier
}

// DomainVerifier checks DNS ownership before certificate issuance.
type DomainVerifier interface {
	DomainVerified(orgID, name string) (bool, error)
}

func (h *Handler) SetDomainVerifier(v DomainVerifier) { h.verifier = v }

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
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	if h.verifier != nil {
		ok, err := h.verifier.DomainVerified(orgID, req.Domain)
		if err != nil || !ok {
			api.WriteError(w, http.StatusForbidden, "domain_not_verified", "verify the domain TXT record before issuing TLS")
			return
		}
	}
	cert, err := h.svc.Issue(r.Context(), userID, orgID, req)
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
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	cert, err := h.svc.Renew(r.Context(), userID, orgID, body.Domain)
	if err != nil {
		switch {
		case errors.Is(err, ErrForbidden):
			api.WriteError(w, http.StatusForbidden, "forbidden", err.Error())
		case errors.Is(err, ErrNotFound):
			api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
		case errors.Is(err, ErrInProgress):
			api.WriteError(w, http.StatusConflict, "in_progress", err.Error())
		default:
			api.WriteError(w, http.StatusBadGateway, "renew_failed", err.Error())
		}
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
	certs, err := h.svc.List(requestctx.OrgID(r.Context()))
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
	cert, err := h.svc.Get(requestctx.OrgID(r.Context()), id)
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
	status, err := h.svc.Status(requestctx.OrgID(r.Context()), id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "certificate not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": status})
}

// Delete handles DELETE /api/v1/ssl/certificates/{id}. Certificates are
// daemon-wide records, so only an admin of the caller's active organization
// may remove one; the caller and domain are written to the audit log.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use DELETE")
		return
	}
	userID := requestctx.UserID(r.Context())
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	orgID := requestctx.OrgID(r.Context())
	id := extractID(r.URL.Path, "/api/v1/ssl/certificates/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing certificate id")
		return
	}
	err := h.svc.Delete(r.Context(), userID, orgID, id)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrOrgRequired):
		api.WriteError(w, http.StatusBadRequest, "missing_org", err.Error())
	case errors.Is(err, ErrForbidden):
		api.WriteError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, ErrNotFound):
		api.WriteError(w, http.StatusNotFound, "not_found", "certificate not found")
	case errors.Is(err, ErrInProgress):
		api.WriteError(w, http.StatusConflict, "in_progress", err.Error())
	default:
		api.WriteError(w, http.StatusInternalServerError, "delete_failed", "could not delete the certificate")
	}
}
