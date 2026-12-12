// Package events builds one activity feed out of the audit log, deployment
// history, and job runs. The Audit page answers "who did what"; this feed
// answers "what happened recently" across all three sources.
package events

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/app"
	"github.com/razad/razad/internal/audit"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/job"
	"github.com/razad/razad/internal/requestctx"
)

// Event is one row of the feed.
type Event struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"` // audit, deployment, job
	Severity   string    `json:"severity"`
	Title      string    `json:"title"`
	Detail     string    `json:"detail"`
	RefID      string    `json:"ref_id"`
	OccurredAt time.Time `json:"occurred_at"`
}

// Handler serves GET /api/v1/events.
type Handler struct {
	audit *audit.Service
	apps  *app.Repository
	jobs  *job.Service
}

// NewHandler wires the feed to its three sources.
func NewHandler(a *audit.Service, apps *app.Repository, jobs *job.Service) *Handler {
	return &Handler{audit: a, apps: apps, jobs: jobs}
}

func tingkatDariStatus(status string) string {
	switch status {
	case "failed", "error":
		return "error"
	case "running", "pending", "queued", "deploying":
		return "info"
	default:
		return "info"
	}
}

func potong(teks string, maks int) string {
	teks = strings.TrimSpace(teks)
	if len(teks) <= maks {
		return teks
	}
	return teks[:maks] + "…"
}

// List handles GET /api/v1/events?kind=&severity=&limit=.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
		return
	}
	userID := requestctx.UserID(r.Context())
	if userID == "" {
		api.WriteError(w, http.StatusUnauthorized, "unauthorized", "not authenticated")
		return
	}

	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}

	// Ambil lebih banyak dari tiap sumber lalu potong setelah digabung, supaya
	// feed tidak didominasi satu jenis saat sumber lain lebih sepi.
	ambil := limit
	if ambil < 50 {
		ambil = 50
	}

	semua := make([]Event, 0, ambil*3)

	if h.audit != nil {
		baris, err := h.audit.Query(audit.QueryFilter{ActorUserID: userID, Limit: ambil})
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read audit events")
			return
		}
		for _, e := range baris {
			semua = append(semua, Event{
				ID:         "audit:" + e.ID,
				Kind:       "audit",
				Severity:   "info",
				Title:      e.Action,
				Detail:     e.EntityType + " " + e.EntityID,
				RefID:      e.EntityID,
				OccurredAt: e.CreatedAt,
			})
		}
	}

	if h.apps != nil {
		deps, err := h.apps.RecentDeploymentsForUser(userID, ambil)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read deployments")
			return
		}
		for _, d := range deps {
			detail := d.AppName
			if teks := strings.TrimSpace(d.Log); teks != "" {
				baris := strings.Split(teks, "\n")
				detail = d.AppName + " · " + potong(baris[len(baris)-1], 120)
			}
			semua = append(semua, Event{
				ID:         "deployment:" + d.ID,
				Kind:       "deployment",
				Severity:   tingkatDariStatus(d.Status),
				Title:      "deploy " + d.Version + " " + d.Status,
				Detail:     detail,
				RefID:      d.AppID,
				OccurredAt: d.CreatedAt,
			})
		}
	}

	if h.jobs != nil && auth.IsOperator(r) {
		runs, err := h.jobs.RecentRuns(ambil)
		if err != nil {
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "cannot read job runs")
			return
		}
		for _, run := range runs {
			detail := run.Output
			if run.Error != "" {
				detail = run.Error
			}
			semua = append(semua, Event{
				ID:         "job:" + run.ID,
				Kind:       "job",
				Severity:   tingkatStatusRun(run.Status),
				Title:      run.JobKind + " " + run.Status,
				Detail:     potong(detail, 160),
				RefID:      run.JobID,
				OccurredAt: run.StartedAt,
			})
		}
	}

	sort.SliceStable(semua, func(i, j int) bool {
		if semua[i].OccurredAt.Equal(semua[j].OccurredAt) {
			return semua[i].ID > semua[j].ID
		}
		return semua[i].OccurredAt.After(semua[j].OccurredAt)
	})

	kind := r.URL.Query().Get("kind")
	severity := r.URL.Query().Get("severity")
	disaring := make([]Event, 0, limit)
	for _, e := range semua {
		if kind != "" && e.Kind != kind {
			continue
		}
		if severity != "" && e.Severity != severity {
			continue
		}
		disaring = append(disaring, e)
		if len(disaring) == limit {
			break
		}
	}

	api.WriteJSON(w, http.StatusOK, map[string]any{"events": disaring})
}

func tingkatStatusRun(status string) string {
	if status == "failed" {
		return "error"
	}
	return "info"
}
