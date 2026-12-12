package database

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/requestctx"
)

func extractID(path, prefix string) string {
	if !strings.HasPrefix(path, prefix) {
		return ""
	}
	id := strings.TrimPrefix(path, prefix)
	if i := strings.IndexByte(id, '/'); i >= 0 {
		id = id[:i]
	}
	return id
}

// Handler exposes database-management endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates a database HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) userID(r *http.Request) string {
	return requestctx.UserID(r.Context())
}

// safeList converts materialized instances to a safe representation, dropping
// passwords and connection strings from the wire response.
func safeList(items []Instance) []SafeInstance {
	out := make([]SafeInstance, 0, len(items))
	for _, i := range items {
		out = append(out, SafeMaterialize(&i))
	}
	return out
}

// List handles GET /api/v1/databases.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	instances, err := h.svc.List(userID)
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "list_failed", "could not list databases")
		return
	}
	api.WriteJSON(w, http.StatusOK, safeList(instances))
}

// Create handles POST /api/v1/databases.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	var req CreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	inst, err := h.svc.Create(userID, req)
	if err != nil {
		code := "create_failed"
		status := http.StatusBadRequest
		switch err {
		case ErrInvalidName, ErrInvalidEngine, ErrInvalidVersion:
			code = "validation_error"
		case ErrNotFound:
			status = http.StatusNotFound
			code = "not_found"
		}
		api.WriteError(w, status, code, err.Error())
		return
	}
	// On create, return the decrypted credentials exactly once via the
	// safe representation + a one-time `initial_credentials` payload. This
	// gives the UI a chance to display the password without persisting it
	// in subsequent list/get responses.
	api.WriteJSON(w, http.StatusCreated, map[string]any{
		"instance":            SafeMaterialize(inst),
		"initial_credentials": h.credentialsOrNil(userID, inst.ID),
	})
}

// Get handles GET /api/v1/databases/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/databases/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing database id")
		return
	}
	inst, err := h.svc.Get(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "database not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, SafeMaterialize(inst))
}

// Credentials handles GET /api/v1/databases/{id}/credentials.
func (h *Handler) Credentials(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/databases/")
	id = strings.TrimSuffix(id, "/credentials")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing database id")
		return
	}
	creds, err := h.svc.RevealCredential(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "database not found")
		return
	}
	// Passwords must never sit in a browser or proxy cache.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	api.WriteJSON(w, http.StatusOK, creds)
}

func (h *Handler) credentialsOrNil(userID, id string) *Credentials {
	creds, err := h.svc.InitialCredentials(userID, id)
	if err != nil {
		return nil
	}
	return creds
}

// Deploy handles POST /api/v1/databases/{id}/deploy.
func (h *Handler) Deploy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/databases/")
	id = strings.TrimSuffix(id, "/deploy")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing database id")
		return
	}
	inst, err := h.svc.Deploy(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "deploy_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, SafeMaterialize(inst))
}

// Stop handles POST /api/v1/databases/{id}/stop.
func (h *Handler) Stop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/databases/")
	id = strings.TrimSuffix(id, "/stop")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing database id")
		return
	}
	inst, err := h.svc.Stop(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "stop_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, SafeMaterialize(inst))
}

// Restart handles POST /api/v1/databases/{id}/restart.
func (h *Handler) Restart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/databases/")
	id = strings.TrimSuffix(id, "/restart")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing database id")
		return
	}
	inst, err := h.svc.Restart(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "restart_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, SafeMaterialize(inst))
}

// Status handles GET /api/v1/databases/{id}/status.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/databases/")
	id = strings.TrimSuffix(id, "/status")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing database id")
		return
	}
	inst, err := h.svc.Status(userID, id)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "status_failed", err.Error())
		return
	}
	api.WriteJSON(w, http.StatusOK, SafeMaterialize(inst))
}

// Delete handles DELETE /api/v1/databases/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use DELETE")
		return
	}
	userID := h.userID(r)
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	id := extractID(r.URL.Path, "/api/v1/databases/")
	if id == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing database id")
		return
	}
	if err := h.svc.Delete(userID, id); err != nil {
		api.WriteError(w, http.StatusNotFound, "not_found", "database not found")
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
