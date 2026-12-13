package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

// Handler exposes the assistant endpoints.
type Handler struct {
	svc      *Service
	adminFor func(orgID, userID string) (bool, error)
}

// NewHandler builds the AI handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// SetOrgAdminCheck injects the organization role lookup. Without it, settings
// writes fail closed; reads stay available to every member.
func (h *Handler) SetOrgAdminCheck(check func(orgID, userID string) (bool, error)) {
	h.adminFor = check
}

func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request, orgID, uid string) bool {
	if h.adminFor == nil {
		api.WriteError(w, http.StatusForbidden, "admin_required", "organization admin authority is required")
		return false
	}
	ok, err := h.adminFor(orgID, uid)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot check organization membership")
		return false
	}
	if !ok {
		api.WriteError(w, http.StatusForbidden, "admin_required", "organization admin authority is required")
		return false
	}
	return true
}

func userID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := requestctx.UserID(r.Context())
	if id == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return "", false
	}
	return id, true
}

func identity(r *http.Request) Identity {
	id := Identity{UserID: requestctx.UserID(r.Context()), OrgID: requestctx.OrgID(r.Context()), Operator: auth.IsOperator(r)}
	if id.OrgID == "" && id.UserID != "" {
		id.OrgID = personalOrg(id.UserID)
	}
	return id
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
	api.WriteJSON(w, http.StatusOK, h.svc.CapabilitiesFor(identity(r)))
}

// Settings handles GET, PUT, and DELETE /api/v1/ai/settings. Settings belong to
// the caller's active organization, so every member shares one provider.
func (h *Handler) Settings(w http.ResponseWriter, r *http.Request) {
	if _, ok := userID(w, r); !ok {
		return
	}
	orgID := identity(r).OrgID
	uid := requestctx.UserID(r.Context())

	switch r.Method {
	case http.MethodGet:
		cfg, err := h.svc.SettingsFor(orgID)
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
		if !h.requireAdmin(w, r, orgID, uid) {
			return
		}
		var in SaveInput
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON")
			return
		}
		if err := h.svc.SaveSettingsFor(orgID, in); err != nil {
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
		cfg, _ := h.svc.SettingsFor(orgID)
		api.WriteJSON(w, http.StatusOK, map[string]any{"configured": cfg != nil, "settings": cfg})

	case http.MethodDelete:
		if !h.requireAdmin(w, r, orgID, uid) {
			return
		}
		if err := h.svc.ClearFor(orgID); err != nil {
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
	if _, ok := userID(w, r); !ok {
		return
	}
	hasil, err := h.svc.TestForOrg(r.Context(), identity(r).OrgID)
	if err != nil {
		tulisGalatProvider(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "reply": strings.TrimSpace(hasil.Reply),
		"provider": hasil.Provider, "model": hasil.Model,
	})
}

func bacaPesan(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON with a message")
		return "", false
	}
	if strings.TrimSpace(in.Message) == "" {
		api.WriteError(w, http.StatusBadRequest, "empty_message", "ask something first")
		return "", false
	}
	return strings.TrimSpace(in.Message), true
}

// Chat handles POST /api/v1/ai/chat.
func (h *Handler) Chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	if _, ok := userID(w, r); !ok {
		return
	}
	message, ok := bacaPesan(w, r)
	if !ok {
		return
	}
	hasil, err := h.svc.ChatAs(r.Context(), identity(r), message)
	if err != nil {
		tulisGalatProvider(w, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, hasil)
}

// ChatStream handles POST /api/v1/ai/chat/stream with server-sent events:
// "tool" while a tool runs, "tool_result" after it, "done" with the final
// ChatResult, and "error" if the turn fails.
func (h *Handler) ChatStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	if _, ok := userID(w, r); !ok {
		return
	}
	message, ok := bacaPesan(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		api.WriteError(w, http.StatusInternalServerError, "stream_unsupported", "streaming is not available")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	emit := func(event string, data any) {
		raw, err := json.Marshal(data)
		if err != nil {
			return
		}
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		flusher.Flush()
	}

	hasil, err := h.svc.ChatStream(r.Context(), identity(r), message, emit)
	if err != nil {
		emit("error", map[string]string{"message": err.Error()})
		return
	}
	emit("done", hasil)
}

// History handles GET and DELETE /api/v1/ai/history for the active organization.
func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
	if _, ok := userID(w, r); !ok {
		return
	}
	id := identity(r)
	switch r.Method {
	case http.MethodGet:
		turns, err := h.svc.History(id.UserID, id.OrgID, 50)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read the history")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"messages": turns})
	case http.MethodDelete:
		if err := h.svc.ClearHistory(id.UserID, id.OrgID); err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot clear the history")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or DELETE")
	}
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
	if _, ok := userID(w, r); !ok {
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/actions/"), "/")
	bagian := strings.Split(rest, "/")
	if len(bagian) != 2 || bagian[0] == "" {
		api.WriteError(w, http.StatusNotFound, "not_found", "unknown action route")
		return
	}
	actionID, keputusan := bagian[0], bagian[1]
	id := identity(r)

	switch keputusan {
	case "confirm":
		hasil, err := h.svc.ConfirmActionAs(r.Context(), id, actionID)
		if err != nil {
			tulisGalatAksi(w, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "result": hasil})
	case "cancel":
		if err := h.svc.CancelAction(r.Context(), id.UserID, actionID); err != nil {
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
