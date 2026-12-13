package update

import (
	"context"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/auth"
)

// Handler exposes the release check and one-click update to the panel.
type Handler struct {
	Version string
	Checker *Checker
	// Executable is the installed binary path; empty means os.Executable().
	Executable string
	// InstalledPath is the only path the panel may replace. A development
	// binary is never updated by the panel.
	InstalledPath string
	// RunUpdate installs the latest release and restarts the service. It is
	// invoked asynchronously after the response is sent.
	RunUpdate func(ctx context.Context) error

	mu      sync.Mutex
	running bool
}

type statusResponse struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	URL       string `json:"url,omitempty"`
	Notes     string `json:"notes,omitempty"`
	Updating  bool   `json:"updating"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !auth.IsOperator(r) {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator access required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.status(w, r)
	case http.MethodPost:
		h.apply(w, r)
	default:
		api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET or POST")
	}
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	resp := statusResponse{Current: h.Version}
	if rel, available, err := h.Checker.Check(r.Context(), h.Version); err == nil {
		resp.Latest = rel.Version
		resp.Available = available
		resp.URL = rel.URL
		resp.Notes = rel.Notes
	} else {
		resp.Latest = ""
	}
	h.mu.Lock()
	resp.Updating = h.running
	h.mu.Unlock()
	api.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) apply(w http.ResponseWriter, r *http.Request) {
	if h.RunUpdate == nil {
		api.WriteError(w, http.StatusConflict, "updates_unavailable", "this build cannot update itself")
		return
	}
	if h.Version == "" || h.Version == "dev" {
		api.WriteError(w, http.StatusConflict, "not_installed", "development builds are updated from the CLI")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		api.WriteError(w, http.StatusInternalServerError, "no_executable", err.Error())
		return
	}
	if eval, err := os.Readlink("/proc/self/exe"); err == nil {
		exe = eval
	}
	want := h.InstalledPath
	if want == "" {
		want = "/usr/local/bin/razad-daemon"
	}
	if exe != want {
		api.WriteError(w, http.StatusConflict, "not_installed", "the daemon is not running from the installed path")
		return
	}

	h.mu.Lock()
	if h.running {
		h.mu.Unlock()
		api.WriteError(w, http.StatusConflict, "update_pending", "an update is already running")
		return
	}
	h.running = true
	h.mu.Unlock()

	rel, available, err := h.Checker.Check(r.Context(), h.Version)
	if err != nil || !available {
		h.mu.Lock()
		h.running = false
		h.mu.Unlock()
		if err != nil {
			api.WriteError(w, http.StatusBadGateway, "check_failed", err.Error())
		} else {
			api.WriteError(w, http.StatusConflict, "up_to_date", "already on the latest release")
		}
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		defer func() {
			h.mu.Lock()
			h.running = false
			h.mu.Unlock()
		}()
		_ = h.RunUpdate(ctx)
	}()
	api.WriteJSON(w, http.StatusAccepted, map[string]string{
		"status":  "updating",
		"version": rel.Version,
	})
}
