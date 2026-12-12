package metrics

import (
	"errors"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/app"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes per-app metrics.
type Handler struct {
	svc  *Service
	apps *app.Service
}

// NewHandler wires metrics to the app service for ownership checks.
func NewHandler(svc *Service, apps *app.Service) *Handler {
	return &Handler{svc: svc, apps: apps}
}

// App handles GET /api/v1/apps/{id}/metrics.
func (h *Handler) App(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	appID := appIDFromPath(r.URL.Path)
	if appID == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing app id")
		return
	}
	// Ownership check: a foreign app answers 404, exactly like the other app
	// endpoints, instead of leaking whether it is running.
	if _, err := h.apps.Get(userID, appID); err != nil {
		if errors.Is(err, app.ErrNotFound) {
			api.WriteError(w, http.StatusNotFound, "not_found", "app not found")
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "lookup_failed", "could not read the app")
		return
	}
	api.WriteJSON(w, http.StatusOK, h.svc.App(r.Context(), appID))
}

func appIDFromPath(path string) string {
	const prefix = "/api/v1/apps/"
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(path, prefix)
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[:i]
	}
	return rest
}
