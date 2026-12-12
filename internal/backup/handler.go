package backup

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes backup endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a backup HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// CreateRequest is the body of POST /api/v1/backups.
type CreateRequest struct {
	Kind string `json:"kind"`
}

// List handles GET /api/v1/backups?limit=N.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator only")
		return
	}
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	daftar, err := h.svc.List(limit)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, daftar)
}

// Create handles POST /api/v1/backups and takes the backup synchronously.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator only")
		return
	}
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	var req CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON")
		return
	}
	if req.Kind == "" {
		req.Kind = KindDatabase
	}
	b, err := h.svc.Create(r.Context(), req.Kind)
	if err != nil {
		if strings.Contains(err.Error(), "unknown kind") {
			api.WriteError(w, http.StatusBadRequest, "invalid_kind", err.Error())
			return
		}
		api.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, b)
}

// Item handles /api/v1/backups/{id} and /api/v1/backups/{id}/download.
func (h *Handler) Item(w http.ResponseWriter, r *http.Request) {
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator only")
		return
	}
	sisa := strings.TrimPrefix(r.URL.Path, "/api/v1/backups/")
	id, aksi, _ := strings.Cut(sisa, "/")
	if id == "" {
		api.WriteError(w, http.StatusNotFound, "not_found", "backup id is required")
		return
	}

	switch {
	case aksi == "download" && r.Method == http.MethodGet:
		h.unduh(w, r, id)
	case aksi == "" && r.Method == http.MethodDelete:
		if err := h.svc.Delete(id); err != nil {
			h.tulisError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "unsupported method")
	}
}

func (h *Handler) unduh(w http.ResponseWriter, r *http.Request, id string) {
	b, err := h.svc.repo.FindByID(id)
	if err != nil {
		h.tulisError(w, err)
		return
	}
	f, err := os.Open(h.svc.Path(b))
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "file_missing", "archive is missing on disk")
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+b.Filename+`"`)
	http.ServeContent(w, r, b.Filename, info.ModTime(), f)
}

func (h *Handler) tulisError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	api.WriteError(w, http.StatusInternalServerError, "backup_failed", err.Error())
}
