// Package audit — HTTP handler exposing audit event query.
//
// Audit reads are scoped: users see only events whose actor_user_id matches
// their own id (or whose entity_id is one of their resources). This is a
// conservative default — admin-level visibility is a future cloud feature.
package audit

import (
	"net/http"
	"strconv"
	"time"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes audit endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates an audit HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// EventResponse is the wire shape. It mirrors Event but renames
// MetadataJSON → Metadata for cleaner JSON output.
type EventResponse struct {
	ID          string    `json:"id"`
	ActorUserID string    `json:"actor_user_id"`
	Action      string    `json:"action"`
	EntityType  string    `json:"entity_type"`
	EntityID    string    `json:"entity_id"`
	Metadata    string    `json:"metadata"`
	CreatedAt   time.Time `json:"created_at"`
}

func toEventResponse(e Event) EventResponse {
	return EventResponse{
		ID:          e.ID,
		ActorUserID: e.ActorUserID,
		Action:      e.Action,
		EntityType:  e.EntityType,
		EntityID:    e.EntityID,
		Metadata:    e.MetadataJSON,
		CreatedAt:   e.CreatedAt,
	}
}

// ListEvents handles GET /api/v1/audit/events.
//
// Query params:
//
//	actor      user_id to filter by (default: authenticated user; "*" for any)
//	action     action name (e.g. "app.create")
//	entity_type entity_type (e.g. "app")
//	entity_id   entity_id
//	since       RFC3339 timestamp (inclusive)
//	until       RFC3339 timestamp (inclusive)
//	limit       1..500 (default 50)
func (h *Handler) ListEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	q := r.URL.Query()
	f := QueryFilter{
		ActorUserID: q.Get("actor"),
		Action:      q.Get("action"),
		EntityType:  q.Get("entity_type"),
		EntityID:    q.Get("entity_id"),
	}
	if f.ActorUserID == "" {
		// Default: only show the caller's own events.
		f.ActorUserID = userID
	}
	if v := q.Get("since"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_since", "since must be RFC3339")
			return
		}
		f.Since = &t
	}
	if v := q.Get("until"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_until", "until must be RFC3339")
			return
		}
		f.Until = &t
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			api.WriteError(w, http.StatusBadRequest, "invalid_limit", "limit must be a positive integer")
			return
		}
		f.Limit = n
	}

	// Tenant scoping: a user can only see their own events unless they pass
	// `actor=` matching themselves (or the wildcard "*").
	if q.Get("actor") != "*" && f.ActorUserID != userID {
		api.WriteError(w, http.StatusForbidden, "forbidden", "cannot view other users' audit events")
		return
	}
	// The wildcard spans every tenant, so it is operator-only.
	if q.Get("actor") == "*" {
		if !auth.IsOperator(r) {
			api.WriteError(w, http.StatusForbidden, "forbidden", "operator only")
			return
		}
		f.ActorUserID = ""
	}

	rows, err := h.svc.Query(f)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "query_failed", err.Error())
		return
	}
	out := make([]EventResponse, 0, len(rows))
	for _, e := range rows {
		out = append(out, toEventResponse(e))
	}
	api.WriteJSON(w, http.StatusOK, out)
}
