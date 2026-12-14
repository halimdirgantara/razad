package proxy

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/audit"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes proxy configuration endpoints.
// DomainLookup checks that a domain belongs to an organization.
type DomainLookup interface {
	DomainInOrg(orgID, name string) (bool, error)
	DomainVerified(orgID, name string) (bool, error)
}

type PortLookup interface {
	PortInOrg(orgID string, port int) (bool, error)
}

type Handler struct {
	svc     *Service
	auditor *audit.Service
	domains DomainLookup
}

// SetDomainLookup wires domain ownership checks into apply.
func (h *Handler) SetDomainLookup(d DomainLookup) { h.domains = d }

// NewHandler creates a proxy HTTP handler.
func NewHandler(svc *Service, auditor *audit.Service) *Handler {
	return &Handler{svc: svc, auditor: auditor}
}

type bindingRequest struct {
	Name         string `json:"name"`
	Domain       string `json:"domain"`
	UpstreamHost string `json:"upstream_host"`
	UpstreamPort int    `json:"upstream_port"`
	TLS          bool   `json:"tls"`
	BodyLimitMB  int    `json:"body_limit_mb"`
}

// Render handles POST /api/v1/proxy/render.
func (h *Handler) Render(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	var req bindingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}

	binding := Binding{
		Name:         req.Name,
		Domain:       req.Domain,
		UpstreamHost: req.UpstreamHost,
		UpstreamPort: req.UpstreamPort,
		TLS:          req.TLS,
		BodyLimitMB:  req.BodyLimitMB,
	}
	cfg, err := h.svc.Render(binding)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "render_failed", err.Error())
		return
	}
	if h.auditor != nil {
		_ = h.auditor.Record(r.Context(), userID, "proxy.render", "proxy", req.Name, map[string]any{"domain": req.Domain, "tls": req.TLS})
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"config": cfg})
}

// Apply handles POST /api/v1/proxy/apply.
func (h *Handler) Apply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	var req bindingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	if h.domains != nil {
		ok, err := h.domains.DomainInOrg(orgID, req.Domain)
		if err != nil || !ok {
			api.WriteError(w, http.StatusForbidden, "domain_not_owned", "the domain does not belong to this organization")
			return
		}
		verified, err := h.domains.DomainVerified(orgID, req.Domain)
		if err != nil || !verified {
			api.WriteError(w, http.StatusForbidden, "domain_not_verified", "verify the domain TXT record before applying proxy or TLS")
			return
		}
		if ports, ok := h.domains.(PortLookup); ok {
			owned, err := ports.PortInOrg(orgID, req.UpstreamPort)
			if err != nil || !owned {
				api.WriteError(w, http.StatusForbidden, "upstream_not_owned", "upstream port is not registered to this organization")
				return
			}
		}
	}
	binding := Binding{
		OrgID:        orgID,
		Name:         req.Name,
		Domain:       req.Domain,
		UpstreamHost: req.UpstreamHost,
		UpstreamPort: req.UpstreamPort,
		TLS:          req.TLS,
		BodyLimitMB:  req.BodyLimitMB,
	}
	if err := h.svc.ApplyContext(r.Context(), binding); err != nil {
		api.WriteError(w, http.StatusBadRequest, "apply_failed", err.Error())
		return
	}
	candidate, _ := h.svc.CandidatePath(binding)
	enabled, _ := h.svc.EnabledPath(binding)
	backup, _ := h.svc.BackupPath(binding)
	if h.auditor != nil {
		_ = h.auditor.Record(r.Context(), userID, "proxy.apply", "proxy", req.Name, map[string]any{"domain": req.Domain, "candidate": candidate, "enabled": enabled})
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"status":    "applied",
		"candidate": candidate,
		"enabled":   enabled,
		"backup":    backup,
	})
}

// Rollback handles POST /api/v1/proxy/rollback.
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

	var req bindingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	if h.domains != nil {
		ok, err := h.domains.DomainInOrg(orgID, req.Domain)
		if err != nil || !ok {
			api.WriteError(w, http.StatusForbidden, "domain_not_owned", "the domain does not belong to this organization")
			return
		}
		verified, err := h.domains.DomainVerified(orgID, req.Domain)
		if err != nil || !verified {
			api.WriteError(w, http.StatusForbidden, "domain_not_verified", "verify the domain TXT record before applying proxy or TLS")
			return
		}
		if ports, ok := h.domains.(PortLookup); ok {
			owned, err := ports.PortInOrg(orgID, req.UpstreamPort)
			if err != nil || !owned {
				api.WriteError(w, http.StatusForbidden, "upstream_not_owned", "upstream port is not registered to this organization")
				return
			}
		}
	}
	binding := Binding{
		OrgID:        orgID,
		Name:         req.Name,
		Domain:       req.Domain,
		UpstreamHost: req.UpstreamHost,
		UpstreamPort: req.UpstreamPort,
		TLS:          req.TLS,
		BodyLimitMB:  req.BodyLimitMB,
	}
	if err := h.svc.RollbackContext(r.Context(), binding); err != nil {
		api.WriteError(w, http.StatusBadRequest, "rollback_failed", err.Error())
		return
	}
	if h.auditor != nil {
		_ = h.auditor.Record(r.Context(), userID, "proxy.rollback", "proxy", req.Name, map[string]any{"domain": req.Domain})
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"status": "rolled_back"})
}

// helper for compatibility in tests/clients that want a stringified port.
func stringifyPort(port int) string { return strconv.Itoa(port) }
