// Package settings exposes the account, session, and node facts behind the
// Settings page: profile, password, live sessions, and a read-only snapshot of
// how the daemon was started.
package settings

import (
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/org"
	"github.com/razad/razad/internal/requestctx"
)

// Info describes the running daemon for the Node card. Every value comes from
// config or the build, never from the database.
type Info struct {
	Version           string
	Mode              string
	Port              int
	DataDir           string
	DBPath            string
	Runner            string
	SessionTTLMinutes int
	DiskWarnPercent   float64
	DiskCritPercent   float64
	StartedAt         time.Time
}

// Handler serves /api/v1/settings/* and /api/v1/system/info.
type Handler struct {
	auth *auth.Service
	orgs *org.Repository
	info Info
}

// NewHandler wires the settings handler to the auth service, the organization
// repository, and the startup facts.
func NewHandler(svc *auth.Service, orgs *org.Repository, info Info) *Handler {
	return &Handler{auth: svc, orgs: orgs, info: info}
}

func pengguna(r *http.Request) (string, string, bool) {
	userID := requestctx.UserID(r.Context())
	return userID, requestctx.Token(r.Context()), userID != ""
}

// Profile handles GET (read) and PATCH (rename) /api/v1/settings/profile.
func (h *Handler) Profile(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := pengguna(r)
	if !ok {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	switch r.Method {
	case http.MethodGet:
		user, err := h.auth.UserByID(userID)
		if err != nil {
			api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
			return
		}
		orgs, err := h.orgs.ListMemberships(userID)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read organizations")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{
			"user":          user,
			"organizations": orgs,
		})

	case http.MethodPatch:
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON with a name")
			return
		}
		user, err := h.auth.UpdateProfile(userID, body.Name)
		if err != nil {
			if errors.Is(err, auth.ErrEmptyName) {
				api.WriteError(w, http.StatusBadRequest, "invalid_name", "name must be 1–80 characters")
				return
			}
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot save the profile")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"user": user})

	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or PATCH")
	}
}

// Password handles POST /api/v1/settings/password.
func (h *Handler) Password(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID, token, ok := pengguna(r)
	if !ok {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	var body struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON with both passwords")
		return
	}

	err := h.auth.ChangePassword(userID, body.Current, body.Next, token)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrWrongPassword):
		api.WriteError(w, http.StatusBadRequest, "wrong_password", "current password is wrong")
	case errors.Is(err, auth.ErrWeakPassword):
		api.WriteError(w, http.StatusBadRequest, "weak_password", "the new password must differ and be at least 8 characters")
	default:
		api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot change the password")
	}
}

// Sessions handles GET (list) and DELETE (revoke every other session) on
// /api/v1/settings/sessions.
func (h *Handler) Sessions(w http.ResponseWriter, r *http.Request) {
	userID, token, ok := pengguna(r)
	if !ok {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	switch r.Method {
	case http.MethodGet:
		daftar, err := h.auth.Sessions(userID, token)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read sessions")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"sessions": daftar})

	case http.MethodDelete:
		n, err := h.auth.RevokeOtherSessions(userID, token)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot revoke sessions")
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]any{"revoked": n})

	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or DELETE")
	}
}

// Session handles DELETE /api/v1/settings/sessions/{id}.
func (h *Handler) Session(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use DELETE")
		return
	}
	userID, token, ok := pengguna(r)
	if !ok {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	id := strings.TrimPrefix(r.URL.Path, "/api/v1/settings/sessions/")
	id = strings.Trim(id, "/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing session id")
		return
	}

	err := h.auth.RevokeSession(userID, id, token)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrCurrentSession):
		api.WriteError(w, http.StatusBadRequest, "current_session", "the session in use cannot be revoked here; sign out instead")
	case errors.Is(err, auth.ErrSessionNotFound):
		api.WriteError(w, http.StatusNotFound, "not_found", "session not found")
	default:
		api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot revoke the session")
	}
}

// System handles GET /api/v1/system/info.
func (h *Handler) System(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}

	detik := int64(0)
	if !h.info.StartedAt.IsZero() {
		detik = int64(time.Since(h.info.StartedAt).Seconds())
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{
		"version":             h.info.Version,
		"mode":                h.info.Mode,
		"go_version":          runtime.Version(),
		"os":                  runtime.GOOS,
		"arch":                runtime.GOARCH,
		"uptime_seconds":      detik,
		"port":                h.info.Port,
		"data_dir":            h.info.DataDir,
		"db_path":             h.info.DBPath,
		"process_runner":      h.info.Runner,
		"session_ttl_minutes": h.info.SessionTTLMinutes,
		"disk_warn_percent":   h.info.DiskWarnPercent,
		"disk_crit_percent":   h.info.DiskCritPercent,
	})
}
