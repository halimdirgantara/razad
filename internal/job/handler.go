package job

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes job endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a job HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// CreateRequest is the body of POST /api/v1/jobs.
type CreateRequest struct {
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	IntervalSeconds int    `json:"interval_seconds"`
}

// EnabledRequest is the body of PATCH /api/v1/jobs/{id}.
type EnabledRequest struct {
	Enabled *bool `json:"enabled"`
}

// List handles GET /api/v1/jobs.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator only")
		return
	}
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	jobs, err := h.svc.List()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, jobs)
}

// Create handles POST /api/v1/jobs.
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
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	j, err := h.svc.Create(req.Name, req.Kind, req.IntervalSeconds)
	if err != nil {
		if errors.Is(err, ErrDuplicateKind) {
			api.WriteError(w, http.StatusConflict, "job_exists", err.Error())
			return
		}
		api.WriteError(w, http.StatusBadRequest, "create_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, j)
}

// Item handles /api/v1/jobs/{id} and its subpaths.
func (h *Handler) Item(w http.ResponseWriter, r *http.Request) {
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator only")
		return
	}
	id, sisa := potongID(r.URL.Path)
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_id", "job id is required")
		return
	}

	switch {
	case sisa == "" && r.Method == http.MethodGet:
		j, err := h.svc.Get(id)
		h.tulisHasil(w, j, err)

	case sisa == "" && r.Method == http.MethodDelete:
		if err := h.svc.Delete(id); err != nil {
			h.tulisError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	case sisa == "" && (r.Method == http.MethodPatch || r.Method == http.MethodPost):
		var req EnabledRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
			return
		}
		if req.Enabled == nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_request", "enabled is required")
			return
		}
		if err := h.svc.SetEnabled(id, *req.Enabled); err != nil {
			h.tulisError(w, err)
			return
		}
		j, err := h.svc.Get(id)
		h.tulisHasil(w, j, err)

	case sisa == "/run" && r.Method == http.MethodPost:
		run, err := h.svc.RunNow(r.Context(), id)
		if err != nil && run == nil {
			h.tulisError(w, err)
			return
		}
		status := http.StatusOK
		if run.Status != "success" {
			status = http.StatusBadGateway
		}
		api.WriteJSON(w, status, run)

	case sisa == "/runs" && r.Method == http.MethodGet:
		q := r.URL.Query()
		f := RunFilter{Status: q.Get("status")}
		if v := q.Get("since"); v != "" {
			detik, err := strconv.ParseInt(v, 10, 64)
			if err != nil || detik < 0 {
				api.WriteError(w, http.StatusBadRequest, "invalid_request", "since must be a unix timestamp")
				return
			}
			f.Since = time.Unix(detik, 0).UTC()
		}
		limit, offset := 20, 0
		if v := q.Get("limit"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				limit = n
			}
		}
		if v := q.Get("offset"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				offset = n
			}
		}
		halaman, err := h.svc.Runs(id, f, limit, offset)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				h.tulisError(w, err)
				return
			}
			api.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		api.WriteJSON(w, http.StatusOK, halaman)

	default:
		api.WriteError(w, http.StatusNotFound, "not_found", "unknown job path")
	}
}

func (h *Handler) tulisHasil(w http.ResponseWriter, j *Job, err error) {
	if err != nil {
		h.tulisError(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, j)
}

func (h *Handler) tulisError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrDuplicateKind) {
		api.WriteError(w, http.StatusConflict, "job_exists", err.Error())
		return
	}
	if errors.Is(err, ErrNotFound) {
		api.WriteError(w, http.StatusNotFound, "not_found", "job not found")
		return
	}
	api.WriteError(w, http.StatusBadRequest, "job_failed", err.Error())
}

// potongID memisahkan id job dan sisa path setelahnya.
func potongID(path string) (string, string) {
	const prefix = "/api/v1/jobs/"
	if !strings.HasPrefix(path, prefix) {
		return "", ""
	}
	rest := strings.TrimPrefix(path, prefix)
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		return "", ""
	}
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], "/" + parts[1]
}
