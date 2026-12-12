// Package services reports the daemon's own background workers: the job
// scheduler, log tailers, the WebSocket hub, and notification delivery. The
// Services page is a monitor over these, not a process manager for Redis or
// queue workers — those do not exist in this codebase yet.
package services

import (
	"net/http"
	"runtime"
	"time"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/job"
	"github.com/razad/razad/internal/notification"
	"github.com/razad/razad/internal/observability"
	"github.com/razad/razad/internal/requestctx"
	"github.com/razad/razad/internal/websocket"
)

// Info carries the startup facts the page displays unchanged.
type Info struct {
	Version     string
	Mode        string
	Runner      string
	TickSeconds int
	StartedAt   time.Time
}

// Handler serves GET /api/v1/system/services.
type Handler struct {
	jobs  *job.Service
	hub   *websocket.Hub
	logs  *observability.LogStreamer
	notif *notification.Service
	info  Info
}

// NewHandler wires the monitor to the live components.
func NewHandler(j *job.Service, hub *websocket.Hub, logs *observability.LogStreamer,
	notif *notification.Service, info Info) *Handler {
	return &Handler{jobs: j, hub: hub, logs: logs, notif: notif, info: info}
}

// List handles GET /api/v1/system/services.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	if requestctx.UserID(r.Context()) == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	uptime := int64(0)
	if !h.info.StartedAt.IsZero() {
		uptime = int64(time.Since(h.info.StartedAt).Seconds())
	}

	scheduler := map[string]any{"tick_seconds": h.info.TickSeconds}
	if h.jobs != nil {
		if st, err := h.jobs.Stats(); err == nil {
			scheduler["total"] = st.Total
			scheduler["enabled"] = st.Enabled
			scheduler["next_due_at"] = st.NextDue
			scheduler["last_run_at"] = st.LastRun
		}
	}

	streams := 0
	if h.logs != nil {
		streams = h.logs.Active()
	}

	klien := 0
	if h.hub != nil {
		klien = h.hub.ClientCount()
	}

	kanal, kanalAktif := 0, 0
	if h.notif != nil {
		if daftar, err := h.notif.List(); err == nil {
			kanal = len(daftar)
			for _, ch := range daftar {
				if ch.Enabled {
					kanalAktif++
				}
			}
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{
		"daemon": map[string]any{
			"version":        h.info.Version,
			"mode":           h.info.Mode,
			"runner":         h.info.Runner,
			"uptime_seconds": uptime,
			"goroutines":     runtime.NumGoroutine(),
		},
		"scheduler":     scheduler,
		"log_streams":   map[string]any{"active": streams},
		"websocket":     map[string]any{"clients": klien},
		"notifications": map[string]any{"channels": kanal, "enabled": kanalAktif},
	})
}
