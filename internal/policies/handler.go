// Package policies reports the guardrails the daemon actually enforces. The
// list is derived from configuration and from the constants the code uses, so
// the page cannot drift from behaviour; it is read-only until policies become
// configurable per organization.
package policies

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/audit"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/backup"
	"github.com/razad/razad/internal/job"
	"github.com/razad/razad/internal/requestctx"
)

// Info carries the configuration the policy list is derived from.
type Info struct {
	DiskWarnPercent   float64
	DiskCritPercent   float64
	SessionTTLMinutes int
	AllowedOrigins    []string
	AutoMigrate       bool
	Runner            string
}

// Policy is one enforced rule. The three organization-level rows carry
// Editable and the value currently in force; the rest are daemon facts.
type Policy struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Value        string     `json:"value"`
	Scope        string     `json:"scope"`
	Source       string     `json:"source"`
	Enforcement  string     `json:"enforcement"`
	Status       string     `json:"status"`
	Kind         string     `json:"kind,omitempty"`
	DefaultValue string     `json:"default_value,omitempty"`
	Editable     bool       `json:"editable"`
	Overridden   bool       `json:"overridden"`
	UpdatedBy    string     `json:"updated_by,omitempty"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
}

// Handler serves /api/v1/policies.
type Handler struct {
	info    Info
	svc     *Service
	auditor *audit.Service
}

// NewHandler builds the policy handler. svc stores the per-organization
// overrides; without an organization the list is read-only.
func NewHandler(svc *Service, info Info) *Handler {
	return &Handler{svc: svc, info: info}
}

// SetAuditor attaches the audit recorder used for override changes.
func (h *Handler) SetAuditor(a *audit.Service) { h.auditor = a }

// durasiMenit renders a duration in the unit an operator thinks in, instead of
// Go's "5m0s".
func durasiMenit(d time.Duration) string {
	if d%time.Hour == 0 {
		jam := int(d.Hours())
		if jam == 1 {
			return "1 hour"
		}
		return fmt.Sprintf("%d hours", jam)
	}
	menit := int(d.Minutes())
	if menit == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", menit)
}

func (h *Handler) daftar() []Policy {
	origin := "same host and scheme only"
	if len(h.info.AllowedOrigins) > 0 {
		origin = "same host, plus " + strings.Join(h.info.AllowedOrigins, ", ")
	}

	autoMigrate := "off (run -migrate manually)"
	if h.info.AutoMigrate {
		autoMigrate = "on (embedded migrations run at startup)"
	}

	runner := h.info.Runner
	if runner == "" {
		runner = "local"
	}

	return []Policy{
		{
			ID: "login_throttle", Title: "Login throttle",
			Value:       fmt.Sprintf("%d failed attempts per %s, per address and account", auth.DefaultMaxAttempts, durasiMenit(auth.DefaultWindow)),
			Scope:       "daemon",
			Source:      "built-in",
			Enforcement: "POST /api/v1/auth/login answers 429 with Retry-After",
			Status:      "active",
		},
		{
			ID: "session_ttl", Title: "Session lifetime",
			Value:       fmt.Sprintf("%d minutes", h.info.SessionTTLMinutes),
			Scope:       "account",
			Source:      "config",
			Enforcement: "the auth middleware rejects expired sessions",
			Status:      "active",
		},
		{
			ID: "websocket_origin", Title: "WebSocket origin",
			Value:       origin,
			Scope:       "daemon",
			Source:      "config",
			Enforcement: "the handshake answers 403 for another origin",
			Status:      "active",
		},
		{
			ID: "disk_capacity", Title: "Disk capacity",
			Value:       fmt.Sprintf("warn at %.0f%%, critical at %.0f%%", h.info.DiskWarnPercent, h.info.DiskCritPercent),
			Scope:       "daemon",
			Source:      "config",
			Enforcement: "hourly disk_check job; one notification per level change",
			Status:      "active",
		},
		{
			ID: "job_schedule", Title: "One schedule per job kind",
			Value:       "a second schedule for the same kind is refused",
			Scope:       "daemon",
			Source:      "built-in",
			Enforcement: "POST /api/v1/jobs answers 409 job_exists",
			Status:      "active",
		},
		{
			ID: "job_interval", Title: "Minimum job interval",
			Value:       job.MinInterval.String(),
			Scope:       "daemon",
			Source:      "built-in",
			Enforcement: "job creation rejects a shorter interval",
			Status:      "active",
		},
		{
			ID: "job_page_size", Title: "Run history page size",
			Value:       fmt.Sprintf("at most %d runs per request", job.MaxPageSize),
			Scope:       "daemon",
			Source:      "built-in",
			Enforcement: "the runs endpoint clamps limit",
			Status:      "active",
		},
		{
			ID: "backup_retention", Title: "Backup retention",
			Value:       fmt.Sprintf("newest %d archives kept", backup.DefaultKeep),
			Scope:       "daemon",
			Source:      "built-in",
			Enforcement: "a new backup trims older files",
			Status:      "active",
		},
		{
			ID: "restore_offline", Title: "Restore",
			Value:       "offline only: razad-daemon -restore <file>, with the daemon stopped",
			Scope:       "operator",
			Source:      "built-in",
			Enforcement: "there is no HTTP restore endpoint on purpose",
			Status:      "active",
		},
		{
			ID: "secrets_at_rest", Title: "Secrets at rest",
			Value:       "app environment variables, database credentials, and notification URLs are encrypted",
			Scope:       "daemon",
			Source:      "built-in",
			Enforcement: "the API returns keys and hints, never the value",
			Status:      "active",
		},
		{
			ID: "tenancy", Title: "Tenant isolation",
			Value:       "reads are scoped to the caller's organizations and projects",
			Scope:       "organization",
			Source:      "built-in",
			Enforcement: "a foreign app or deployment answers 404",
			Status:      "active",
		},
		{
			ID: "auto_migrate", Title: "Migrations at startup",
			Value:       autoMigrate,
			Scope:       "daemon",
			Source:      "config",
			Enforcement: "RAZAD_AUTO_MIGRATE",
			Status:      "active",
		},
		{
			ID: "process_runner", Title: "Process runner",
			Value:       runner,
			Scope:       "daemon",
			Source:      "config",
			Enforcement: "RAZAD_PROCESS_RUNNER selects local or systemd",
			Status:      "active",
		},
	}
}

// List handles GET /api/v1/policies.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	if requestctx.UserID(r.Context()) == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	orgID := requestctx.OrgID(r.Context())
	daftar := h.daftar()
	if h.svc != nil && orgID != "" {
		efektif, err := h.svc.Effective(orgID)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read policy overrides")
			return
		}
		for _, e := range efektif {
			daftar = append(daftar, Policy{
				ID:           e.Spec.Key,
				Title:        e.Spec.Title,
				Value:        e.Value,
				Scope:        "organization",
				Source:       "override",
				Enforcement:  e.Spec.Enforcement,
				Status:       "active",
				Kind:         e.Spec.Kind,
				DefaultValue: e.Default,
				Editable:     true,
				Overridden:   e.Overridden,
				UpdatedBy:    e.UpdatedBy,
				UpdatedAt:    e.UpdatedAt,
			})
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{
		"policies": daftar,
		"editable": h.svc != nil && orgID != "",
		"updated":  time.Now().UTC(),
	})
}

// Item handles PUT and DELETE /api/v1/policies/{key}: set an override or drop
// it so the policy falls back to its default.
func (h *Handler) Item(w http.ResponseWriter, r *http.Request) {
	userID := requestctx.UserID(r.Context())
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}
	orgID := requestctx.OrgID(r.Context())
	if orgID == "" {
		api.WriteError(w, http.StatusBadRequest, "missing_org", "no active organization")
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/api/v1/policies/")
	key = strings.Trim(key, "/")
	if key == "" {
		api.WriteError(w, http.StatusBadRequest, "invalid_path", "missing policy key")
		return
	}

	switch r.Method {
	case http.MethodPut, http.MethodPatch:
		var body struct {
			Value string `json:"value"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
			api.WriteError(w, http.StatusBadRequest, "invalid_body", "body must be JSON with a value")
			return
		}
		if err := h.svc.Set(orgID, key, body.Value, userID); err != nil {
			tulisGalatKebijakan(w, err)
			return
		}
		if h.auditor != nil {
			_ = h.auditor.Record(r.Context(), userID, "policy.update", "policy", key, map[string]any{
				"organization_id": orgID, "value": body.Value,
			})
		}
		w.WriteHeader(http.StatusNoContent)

	case http.MethodDelete:
		if err := h.svc.Delete(orgID, key); err != nil {
			tulisGalatKebijakan(w, err)
			return
		}
		if h.auditor != nil {
			_ = h.auditor.Record(r.Context(), userID, "policy.reset", "policy", key, map[string]any{
				"organization_id": orgID,
			})
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use PUT or DELETE")
	}
}

func tulisGalatKebijakan(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUnknownPolicy):
		api.WriteError(w, http.StatusNotFound, "unknown_policy", err.Error())
	case errors.Is(err, ErrInvalidValue):
		api.WriteError(w, http.StatusBadRequest, "invalid_value", err.Error())
	default:
		api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot save the policy")
	}
}
