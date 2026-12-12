package ai

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes the assistant endpoints.
type Handler struct {
	svc *Service
}

// NewHandler builds the AI handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func userID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := requestctx.UserID(r.Context())
	if id == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return "", false
	}
	return id, true
}

// Index handles GET /api/v1/ai: provider presets, tools, and safety notes.
func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	if _, ok := userID(w, r); !ok {
		return
	}
	api.WriteJSON(w, http.StatusOK, h.svc.Capabilities())
}

// Settings handles GET, PUT, and DELETE /api/v1/ai/settings.
func (h *Handler) Settings(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}

	switch r.Method {
	case http.MethodGet:
		cfg, err := h.svc.Settings(id)
		if errors.Is(err, ErrNoSettings) {
			api.WriteJSON(w, http.StatusOK, map[string]any{"configured": false})
			return
		}
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read the assistant settings")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"configured": true, "settings": cfg})

	case http.MethodPut, http.MethodPatch:
		var in SaveInput
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON")
			return
		}
		if err := h.svc.SaveSettings(id, in); err != nil {
			switch {
			case errors.Is(err, ErrUnknownProvider):
				api.WriteError(w, http.StatusBadRequest, "unknown_provider", err.Error())
			case errors.Is(err, ErrMissingKey), errors.Is(err, ErrMissingModel), errors.Is(err, ErrMissingBaseURL):
				api.WriteError(w, http.StatusBadRequest, "incomplete_settings", err.Error())
			default:
				api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot save the assistant settings")
			}
			return
		}
		cfg, _ := h.svc.Settings(id)
		api.WriteJSON(w, http.StatusOK, map[string]any{"configured": cfg != nil, "settings": cfg})

	case http.MethodDelete:
		if err := h.svc.Clear(id); err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot clear the assistant settings")
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET, PUT, or DELETE")
	}
}

// Test handles POST /api/v1/ai/test.
func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	hasil, err := h.svc.TestFor(r.Context(), id)
	if err != nil {
		tulisGalatProvider(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "reply": strings.TrimSpace(hasil.Reply),
		"provider": hasil.Provider, "model": hasil.Model,
	})
}

// Chat handles POST /api/v1/ai/chat.
func (h *Handler) Chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON with a message")
		return
	}
	if strings.TrimSpace(in.Message) == "" {
		api.WriteError(w, http.StatusBadRequest, "empty_message", "ask something first")
		return
	}

	hasil, err := h.svc.Chat(r.Context(), id, in.Message)
	if err != nil {
		tulisGalatProvider(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, hasil)
}

func tulisGalatProvider(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNoSettings):
		api.WriteError(w, http.StatusPreconditionFailed, "not_configured", "set up a provider first")
	case errors.Is(err, ErrDisabled):
		api.WriteError(w, http.StatusPreconditionFailed, "disabled", "the assistant is turned off")
	case errors.Is(err, ErrUnknownProvider):
		api.WriteError(w, http.StatusBadRequest, "unknown_provider", err.Error())
	default:
		api.WriteError(w, http.StatusBadGateway, "provider_error", err.Error())
	}
}

// Action handles POST /api/v1/ai/actions/{id}/confirm and .../cancel.
func (h *Handler) Action(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/actions/"), "/")
	bagian := strings.Split(rest, "/")
	if len(bagian) != 2 || bagian[0] == "" {
		api.WriteError(w, http.StatusNotFound, "not_found", "unknown action route")
		return
	}
	actionID, keputusan := bagian[0], bagian[1]

	switch keputusan {
	case "confirm":
		hasil, err := h.svc.ConfirmAction(r.Context(), id, actionID)
		if err != nil {
			tulisGalatAksi(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "result": hasil})
	case "cancel":
		if err := h.svc.CancelAction(r.Context(), id, actionID); err != nil {
			tulisGalatAksi(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		api.WriteError(w, http.StatusNotFound, "not_found", "unknown action route")
	}
}

func tulisGalatAksi(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrActionNotFound):
		api.WriteError(w, http.StatusNotFound, "action_not_found", err.Error())
	case errors.Is(err, ErrActionExpired):
		api.WriteError(w, http.StatusGone, "action_expired", err.Error())
	case errors.Is(err, ErrActionFailed):
		api.WriteError(w, http.StatusUnprocessableEntity, "action_failed", err.Error())
	case errors.Is(err, ErrActionPending):
		api.WriteError(w, http.StatusConflict, "action_pending", err.Error())
	default:
		api.WriteError(w, http.StatusInternalServerError, "action_failed", "could not handle the action")
	}
}
