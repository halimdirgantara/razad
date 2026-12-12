package org

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes org-related HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates an org HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Create handles POST /api/v1/orgs.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}

	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}

	org, err := h.svc.Create(req.Name, req.Slug, userID)
	if err != nil {
		code := "create_failed"
		msg := err.Error()
		switch err {
		case ErrInvalidSlug:
			code = "validation_error"
		case ErrSlugTaken:
			code = "slug_taken"
		}
		api.WriteError(w, http.StatusConflict, code, msg)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(org)
}

// List handles GET /api/v1/orgs.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	orgs, err := h.svc.ListMemberships(userID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", "could not list organizations")
		return
	}

	if orgs == nil {
		orgs = []Membership{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(orgs)
}

func memberError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		api.WriteError(w, http.StatusNotFound, "not_found", "organization or member not found")
	case errors.Is(err, ErrForbidden):
		api.WriteError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, ErrInvalidRole):
		api.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
	case errors.Is(err, ErrUserNotFound):
		api.WriteError(w, http.StatusNotFound, "user_not_found", err.Error())
	case errors.Is(err, ErrAlreadyMember):
		api.WriteError(w, http.StatusConflict, "already_exists", "that account is already a member")
	case errors.Is(err, ErrOwnerProtected):
		api.WriteError(w, http.StatusConflict, "owner_protected", err.Error())
	case errors.Is(err, ErrLastAdmin):
		api.WriteError(w, http.StatusConflict, "last_admin", err.Error())
	default:
		api.WriteError(w, http.StatusInternalServerError, "member_failed", "could not apply the membership change")
	}
}

// Members handles /api/v1/orgs/{id}/members and .../members/{userID}.
func (h *Handler) Members(w http.ResponseWriter, r *http.Request) {
	userID := auth.GetUserID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/orgs/"), "/")
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] != "members" {
		api.WriteError(w, http.StatusNotFound, "not_found", "unknown organization route")
		return
	}
	orgID := parts[0]

	// /orgs/{id}/members
	if len(parts) == 2 {
		switch r.Method {
		case http.MethodGet:
			members, err := h.svc.Members(orgID, userID)
			if err != nil {
				memberError(w, err)
				return
			}
			api.WriteJSON(w, http.StatusOK, members)
		case http.MethodPost:
			var req struct {
				Email string `json:"email"`
				Role  string `json:"role"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
				return
			}
			member, err := h.svc.AddMemberByEmail(orgID, userID, req.Email, req.Role)
			if err != nil {
				memberError(w, err)
				return
			}
			api.WriteJSON(w, http.StatusCreated, member)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or POST")
		}
		return
	}

	// /orgs/{id}/members/{userID}
	if len(parts) == 3 {
		target := parts[2]
		switch r.Method {
		case http.MethodPatch:
			var req struct {
				Role string `json:"role"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
				return
			}
			if err := h.svc.UpdateMemberRole(orgID, userID, target, req.Role); err != nil {
				memberError(w, err)
				return
			}
			api.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		case http.MethodDelete:
			if err := h.svc.RemoveMemberByID(orgID, userID, target); err != nil {
				memberError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use PATCH or DELETE")
		}
		return
	}

	api.WriteError(w, http.StatusNotFound, "not_found", "unknown organization route")
}
