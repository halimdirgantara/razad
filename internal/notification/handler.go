package notification

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes notification endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a notification HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// CreateRequest is the body of POST /api/v1/notifications.
type CreateRequest struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	URL    string   `json:"url"`
	Token  string   `json:"token"`
	ChatID string   `json:"chat_id"`
	Events []string `json:"events"`
}

// EnabledRequest is the body of PATCH /api/v1/notifications/{id}.
type EnabledRequest struct {
	Enabled *bool `json:"enabled"`
}

// List handles GET /api/v1/notifications.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if !h.requireOperator(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	daftar, err := h.svc.List()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, daftar)
}

// Create handles POST /api/v1/notifications.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if !h.requireOperator(w, r) {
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
		req.Kind = KindTelegram
	}
	var ch *Channel
	var err error
	if req.Kind == KindTelegram {
		ch, err = h.svc.CreateTelegram(req.Name, req.Token, req.ChatID, req.Events)
	} else {
		ch, err = h.svc.Create(req.Name, req.Kind, req.URL, req.Events)
	}
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_channel", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusCreated, ch)
}

// Item handles PATCH, DELETE, and POST /test on one channel.
func (h *Handler) Item(w http.ResponseWriter, r *http.Request) {
	if !h.requireOperator(w, r) {
		return
	}
	sisa := strings.TrimPrefix(r.URL.Path, "/api/v1/notifications/")
	id, aksi, _ := strings.Cut(sisa, "/")
	if id == "" {
		api.WriteError(w, http.StatusNotFound, "not_found", "channel id is required")
		return
	}

	switch {
	case aksi == "test" && r.Method == http.MethodPost:
		if err := h.svc.Test(id); err != nil {
			h.tulisError(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "sent"})

	case aksi == "" && r.Method == http.MethodPatch:
		var req EnabledRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Enabled == nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_body", "enabled is required")
			return
		}
		if err := h.svc.SetEnabled(id, *req.Enabled); err != nil {
			h.tulisError(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]bool{"enabled": *req.Enabled})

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

func (h *Handler) requireOperator(w http.ResponseWriter, r *http.Request) bool {
	if auth.IsOperator(r) {
		return true
	}
	api.WriteError(w, http.StatusForbidden, "operator_required", "daemon operator authority is required")
	return false
}

func (h *Handler) tulisError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		api.WriteError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	api.WriteError(w, http.StatusBadGateway, "delivery_failed", err.Error())
}
