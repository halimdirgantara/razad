package disk

import (
	"net/http"

	"github.com/razad/razad/internal/api"
)

// Handler exposes capacity information to the panel.
type Handler struct {
	svc *Service
}

// NewHandler creates a disk HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Usage handles GET /api/v1/system/disk.
func (h *Handler) Usage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	u, err := h.svc.Usage()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "disk_unavailable", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, u)
}
