package systemdeps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	ErrUnknownProfile = errors.New("systemdeps: unknown profile")
	ErrInstalled      = errors.New("systemdeps: already installed")
	ErrBusy           = errors.New("systemdeps: another install is running")
	ErrNoPassword     = errors.New("systemdeps: root password is required")
)

const (
	maxLog       = 32 << 10
	installLimit = 20 * time.Minute
)

// Status is the state of the single install slot.
type Status struct {
	Running    bool      `json:"running"`
	ProfileID  string    `json:"profile_id,omitempty"`
	State      string    `json:"state"`
	Log        string    `json:"log,omitempty"`
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

// Runner executes one privileged command with the password on stdin.
type Runner interface {
	Run(ctx context.Context, password []byte, argv []string) (string, error)
}

// Auditor records profiles and outcomes, never passwords.
type Auditor interface {
	Record(ctx context.Context, actorID, action, entityType, entityID string, metadata map[string]any) error
}

// Service serialises installs and keeps the latest status in memory.
type Service struct {
	mu        sync.Mutex
	runner    Runner
	auditor   Auditor
	status    Status
	installed func(Profile) bool
}

// NewService builds the installer with a real sudo runner.
func NewService() *Service {
	return &Service{runner: &sudoRunner{}, status: Status{State: "idle"}, installed: func(p Profile) bool { return p.Installed() }}
}

// NewServiceWithRunner is for tests.
func NewServiceWithRunner(r Runner) *Service {
	return &Service{runner: r, status: Status{State: "idle"}, installed: func(p Profile) bool { return p.Installed() }}
}

// SetAuditor attaches audit recording.
func (s *Service) SetAuditor(a Auditor) { s.auditor = a }

// List returns the catalog with installed flags.
func (s *Service) List() []map[string]any {
	out := make([]map[string]any, 0, len(Catalog))
	for _, p := range Catalog {
		out = append(out, map[string]any{
			"id": p.ID, "label": p.Label, "description": p.Description,
			"installed": s.isInstalled(p),
		})
	}
	return out
}

// Status returns a copy of the current install state.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Start validates the profile and begins a background install. The password
// slice is zeroed by the worker after the last command.
func (s *Service) Start(ctx context.Context, actorID, profileID string, password []byte) error {
	profile, ok := Find(profileID)
	if !ok {
		return ErrUnknownProfile
	}
	if len(password) == 0 {
		return ErrNoPassword
	}
	if s.isInstalled(profile) {
		return ErrInstalled
	}
	s.mu.Lock()
	if s.status.Running {
		s.mu.Unlock()
		return ErrBusy
	}
	s.status = Status{Running: true, ProfileID: profileID, State: "running", StartedAt: time.Now()}
	s.mu.Unlock()

	// Take a private copy and clear the caller's slice before the worker
	// starts, so no caller can race with the worker's final zeroing.
	owned := append([]byte(nil), password...)
	for i := range password {
		password[i] = 0
	}
	go s.run(actorID, profile, owned)
	return nil
}

func (s *Service) run(actorID string, profile Profile, password []byte) {
	defer func() {
		for i := range password {
			password[i] = 0
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), installLimit)
	defer cancel()

	s.audit(ctx, actorID, "dependency.install.start", profile.ID, nil)
	var log strings.Builder
	var runErr error
	for _, argv := range profile.Steps {
		s.appendLog(&log, fmt.Sprintf("$ %s\n", strings.Join(argv, " ")))
		out, err := s.runner.Run(ctx, password, argv)
		s.appendLog(&log, out)
		if err != nil {
			runErr = fmt.Errorf("%s: %w", argv[0], err)
			break
		}
	}

	s.mu.Lock()
	s.status.Running = false
	s.status.FinishedAt = time.Now()
	s.status.Log = tail(log.String(), maxLog)
	if runErr != nil {
		s.status.State = "failed"
		s.status.Error = runErr.Error()
	} else if s.isInstalled(profile) {
		s.status.State = "success"
	} else {
		s.status.State = "failed"
		s.status.Error = "commands finished but the binary is still missing from PATH"
	}
	state := s.status.State
	errText := s.status.Error
	s.mu.Unlock()

	meta := map[string]any{"profile": profile.ID, "state": state}
	if errText != "" {
		meta["error"] = errText
	}
	s.audit(context.Background(), actorID, "dependency.install."+state, profile.ID, meta)
}

func (s *Service) isInstalled(p Profile) bool {
	if s.installed == nil {
		return p.Installed()
	}
	return s.installed(p)
}

func (s *Service) appendLog(b *strings.Builder, text string) {
	if text == "" {
		return
	}
	if b.Len() < maxLog*2 {
		b.WriteString(text)
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
	}
}

func (s *Service) audit(ctx context.Context, actorID, action, profile string, extra map[string]any) {
	if s.auditor == nil {
		return
	}
	meta := map[string]any{"profile": profile}
	for k, v := range extra {
		meta[k] = v
	}
	_ = s.auditor.Record(ctx, actorID, action, "dependency", profile, meta)
}

func tail(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[len(s)-limit:]
}

// sudoRunner runs a fixed argv under sudo with the password written to stdin.
type sudoRunner struct{}

func (r *sudoRunner) Run(ctx context.Context, password []byte, argv []string) (string, error) {
	sudo, err := exec.LookPath("sudo")
	if err != nil {
		return "", errors.New("sudo is not installed")
	}
	args := append([]string{"-S", "-k", "-p", "", "--"}, argv...)
	cmd := exec.CommandContext(ctx, sudo, args...)
	cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "APT_LISTCHANGES_FRONTEND=none")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	input := make([]byte, len(password)+1)
	copy(input, password)
	input[len(password)] = '\n'
	cmd.Stdin = bytes.NewReader(input)
	out, runErr := cmd.CombinedOutput()
	for i := range input {
		input[i] = 0
	}
	text := string(out)
	if len(password) > 0 {
		text = strings.ReplaceAll(text, string(password), "***")
	}
	return text, runErr
}
