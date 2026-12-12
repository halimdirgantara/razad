// Package policies reports the guardrails the daemon actually enforces. The
// list is derived from configuration and from the constants the code uses, so
// the page cannot drift from behaviour; it is read-only until policies become
// configurable per organization.
package policies

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/razad/razad/internal/api"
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

// Policy is one enforced rule.
type Policy struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Value       string `json:"value"`
	Scope       string `json:"scope"`
	Source      string `json:"source"`
	Enforcement string `json:"enforcement"`
	Status      string `json:"status"`
}

// Handler serves GET /api/v1/policies.
type Handler struct {
	info Info
}

// NewHandler builds the policy list handler.
func NewHandler(info Info) *Handler { return &Handler{info: info} }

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

	api.WriteJSON(w, http.StatusOK, map[string]any{
		"policies": h.daftar(),
		"editable": false,
		"updated":  time.Now().UTC(),
	})
}
