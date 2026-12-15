package appcenter

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Catalog handles GET /api/v1/appcenter/catalog.
func (h *Handler) Catalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"packages": h.svc.List()})
}

// Status handles GET /api/v1/appcenter/status.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	api.WriteJSON(w, http.StatusOK, h.svc.Status())
}

// Install handles POST /api/v1/appcenter/install with {"id":"nodejs"}.
func (h *Handler) Install(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "operator_required", "only an operator may install packages")
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON")
		return
	}
	status, err := h.svc.Start(r.Context(), requestctx.UserID(r.Context()), in.ID)
	if err != nil {
		switch {
		case errors.Is(err, ErrUnknown):
			api.WriteError(w, http.StatusNotFound, "unknown_package", "package is not in the catalog")
		case errors.Is(err, ErrBusy):
			api.WriteError(w, http.StatusConflict, "install_running", "another install is running")
		case errors.Is(err, ErrNoHelper):
			api.WriteError(w, http.StatusConflict, "helper_unavailable", "the privileged root helper is not configured")
		default:
			api.WriteError(w, http.StatusInternalServerError, "install_failed", "could not start the install")
		}
		return
	}
	api.WriteJSON(w, http.StatusAccepted, status)
}
