package systemdeps

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes the operator-only dependency installer.
type Handler struct {
	svc     *Service
	trusted []*net.IPNet
}

// NewHandler builds the HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// SetTrustedNetworks allows extra source networks (for example a reverse proxy
// or a VM port-forward) to submit the password. Loopback is always accepted.
func (h *Handler) SetTrustedNetworks(cidrs []string) error {
	h.trusted = nil
	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !strings.Contains(raw, "/") {
			raw += "/32"
		}
		_, netw, err := net.ParseCIDR(raw)
		if err != nil {
			return err
		}
		h.trusted = append(h.trusted, netw)
	}
	return nil
}

// List handles GET /api/v1/system/dependencies.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	if !h.allowed(w, r) {
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"dependencies": h.svc.List()})
}

// Status handles GET /api/v1/system/dependencies/status.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	if !h.allowed(w, r) {
		return
	}
	api.WriteJSON(w, http.StatusOK, h.svc.Status())
}

// Install handles POST /api/v1/system/dependencies/install with
// {"profile_id":"php80","password":"..."} and returns 202 immediately.
func (h *Handler) Install(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	if !h.allowed(w, r) {
		return
	}
	if !h.secure(r) {
		api.WriteError(w, http.StatusConflict, "tls_required",
			"the root password is only accepted over TLS or from loopback; open the panel directly on the server or through an HTTPS proxy on the same host")
		return
	}
	var in struct {
		ProfileID string `json:"profile_id"`
		Password  string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON")
		return
	}
	if strings.ContainsAny(in.Password, "\r\n") {
		api.WriteError(w, http.StatusBadRequest, "invalid_password", "the password must be a single line")
		return
	}
	if len(in.Password) > 512 {
		api.WriteError(w, http.StatusBadRequest, "invalid_password", "the password is too long")
		return
	}
	password := []byte(in.Password)
	if err := h.svc.Start(r.Context(), requestctx.UserID(r.Context()), in.ProfileID, password); err != nil {
		for i := range password {
			password[i] = 0
		}
		switch {
		case errors.Is(err, ErrUnknownProfile):
			api.WriteError(w, http.StatusNotFound, "unknown_profile", err.Error())
		case errors.Is(err, ErrInstalled):
			api.WriteError(w, http.StatusConflict, "already_installed", err.Error())
		case errors.Is(err, ErrBusy):
			api.WriteError(w, http.StatusConflict, "install_running", err.Error())
		case errors.Is(err, ErrNoPassword):
			api.WriteError(w, http.StatusBadRequest, "password_required", err.Error())
		default:
			api.WriteError(w, http.StatusInternalServerError, "install_failed", "could not start the install")
		}
		return
	}
	api.WriteJSON(w, http.StatusAccepted, h.svc.Status())
}

func (h *Handler) allowed(w http.ResponseWriter, r *http.Request) bool {
	if requestctx.UserID(r.Context()) == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return false
	}
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "operator_required", "only an operator may install system dependencies")
		return false
	}
	return true
}

// secure accepts the root password only over TLS, from loopback, or from an
// explicitly trusted network. The daemon serves HTTP, so loopback covers a
// local panel and a reverse proxy on the same host; a remote plain-HTTP panel
// is refused unless its network was configured by the operator.
func (h *Handler) secure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, netw := range h.trusted {
		if netw.Contains(ip) {
			return true
		}
	}
	return false
}
