// Package appcenter exposes a fixed package catalog and asks the root helper
// to install one entry. Clients never send package names or commands.
package appcenter

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/razad/razad/internal/catalog"
)

var (
	ErrUnknown  = errors.New("appcenter: unknown package")
	ErrBusy     = errors.New("appcenter: another install is running")
	ErrNoHelper = errors.New("appcenter: the root helper is not configured")
)

// Installer is satisfied by the appctl client.
type Installer interface {
	InstallPackage(ctx context.Context, packageID string) (string, error)
}

// Auditor records an install attempt.
type Auditor interface {
	Record(ctx context.Context, actorUserID, action, entityType, entityID string, metadata map[string]any) error
}

// Package is the public catalog row.
type Package struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Kind        string `json:"kind"`
	Installed   bool   `json:"installed"`
}

// Status is the current/last install.
type Status struct {
	PackageID  string    `json:"package_id,omitempty"`
	State      string    `json:"state"`
	Running    bool      `json:"running"`
	Output     string    `json:"output,omitempty"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

type Service struct {
	installer Installer
	auditor   Auditor

	mu      sync.Mutex
	running bool
	status  Status
}

func NewService(installer Installer) *Service {
	return &Service{installer: installer, status: Status{State: "idle"}}
}

func (s *Service) SetAuditor(a Auditor) { s.auditor = a }

// List returns the closed catalog with installed markers.
func (s *Service) List() []Package {
	out := make([]Package, 0, len(catalog.Entries))
	for _, entry := range catalog.Entries {
		out = append(out, Package{
			ID: entry.ID, Label: entry.Label, Description: entry.Description,
			Category: entry.Category, Kind: entry.Kind, Installed: entry.Installed(),
		})
	}
	return out
}

// Start validates the package and launches the install in the background.
func (s *Service) Start(ctx context.Context, userID, packageID string) (Status, error) {
	entry, ok := catalog.Find(packageID)
	if !ok {
		return Status{}, ErrUnknown
	}
	if s.installer == nil {
		return Status{}, ErrNoHelper
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return Status{}, ErrBusy
	}
	s.running = true
	s.status = Status{PackageID: entry.ID, State: "running", Running: true, StartedAt: time.Now().UTC()}
	current := s.status
	s.mu.Unlock()

	go s.run(userID, entry.ID)
	return current, nil
}

func (s *Service) run(userID, packageID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	output, err := s.installer.InstallPackage(ctx, packageID)
	status := Status{PackageID: packageID, State: "done", FinishedAt: time.Now().UTC()}
	if err != nil {
		status.State = "failed"
		status.Error = err.Error()
	}
	status.Output = truncate(output, 16<<10)

	s.mu.Lock()
	s.running = false
	s.status = status
	s.mu.Unlock()

	if s.auditor != nil {
		_ = s.auditor.Record(context.Background(), userID, "appcenter.install", "package", packageID,
			map[string]any{"status": status.State, "output": truncate(status.Output, 2<<10)})
	}
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func truncate(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return fmt.Sprintf("%s\n… truncated", value[:limit])
}
