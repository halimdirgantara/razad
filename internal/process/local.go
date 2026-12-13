package process

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// signalGroup mengirim sinyal ke seluruh grup proses; fallback ke pid tunggal
// kalau grupnya tidak ada (mis. proses dibuat sebelum Setpgid dipakai).
func signalGroup(pid int, sig syscall.Signal) error {
	if err := syscall.Kill(-pid, sig); err != nil {
		return syscall.Kill(pid, sig)
	}
	return nil
}

// localRunner manages processes by forking exec.Cmd instances and tracking
// them via PID files. Used for development and testing where systemd is
// not available.
type procEntry struct {
	cmd  *exec.Cmd
	done chan struct{} // closed by the Wait goroutine for this process
}

type localRunner struct {
	dataDir string
	pidDir  string
	mu      sync.Mutex
	procs   map[string]*procEntry
	locks   map[string]*sync.Mutex
}

func newLocalRunner(dataDir string) *localRunner {
	pidDir := filepath.Join(dataDir, "pids")
	return &localRunner{
		dataDir: dataDir,
		pidDir:  pidDir,
		procs:   make(map[string]*procEntry),
		locks:   make(map[string]*sync.Mutex),
	}
}

// lingkunganAplikasi builds a minimal environment for app code. The daemon's
// own environment is not inherited: RAZAD_SECRET_KEY and every other daemon
// setting stay out of reach of the application process.
func lingkunganAplikasi(workDir string, extra []string) []string {
	base := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + workDir,
		"PWD=" + workDir,
		"TMPDIR=" + filepath.Join(workDir, ".tmp"),
	}
	for _, key := range []string{"LANG", "LC_ALL", "TZ"} {
		if v := os.Getenv(key); v != "" {
			base = append(base, key+"="+v)
		}
	}
	_ = os.MkdirAll(filepath.Join(workDir, ".tmp"), 0o700)
	return append(base, extra...)
}

// EnvironmentForApp is the allowlisted environment for app code and build
// commands. It never inherits RAZAD_* settings from the daemon.
func EnvironmentForApp(workDir string, extra []string) []string {
	return lingkunganAplikasi(workDir, extra)
}

func (r *localRunner) Start(ctx context.Context, name, command string, env []string, workDir string) error {
	if err := os.MkdirAll(r.pidDir, 0755); err != nil {
		return fmt.Errorf("process: create pid dir: %w", err)
	}

	// Serialize operations for this app. Without this, two concurrent starts
	// both observe "stopped" and the second overwrites the first entry.
	appMu := r.lockFor(name)
	appMu.Lock()
	defer appMu.Unlock()

	if state, _ := r.Status(ctx, name); state == StateRunning {
		return nil
	}
	if command == "" {
		return fmt.Errorf("%w: empty command for %s", ErrStartFailed, name)
	}

	cmd := exec.CommandContext(context.Background(), "/bin/sh", "-lc", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Dir = workDir
	cmd.Env = EnvironmentForApp(workDir, env)

	logDir := filepath.Join(r.dataDir, "logs", name)
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return fmt.Errorf("process: create log dir: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(logDir, "output.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("process: open log file: %w", err)
	}
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Start(); err != nil {
		f.Close()
		return fmt.Errorf("%w: %v", ErrStartFailed, err)
	}

	pidFile := filepath.Join(r.pidDir, name+".pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d", cmd.Process.Pid)), 0644); err != nil {
		slog.Warn("process: failed to write pid file", "name", name, "error", err)
	}

	entry := &procEntry{cmd: cmd, done: make(chan struct{})}
	r.mu.Lock()
	r.procs[name] = entry
	r.mu.Unlock()
	go func(entry *procEntry) {
		defer f.Close()
		_ = cmd.Wait()
		close(entry.done)
	}(entry)

	slog.Info("process started", "name", name, "pid", cmd.Process.Pid, "workDir", workDir)
	return nil
}

func (r *localRunner) Stop(ctx context.Context, name string) error {
	appMu := r.lockFor(name)
	appMu.Lock()
	defer appMu.Unlock()

	if entry := r.tracked(name); entry != nil {
		if r.finished(entry) {
			r.cleanupPID(name)
			r.forget(name, entry)
			return nil
		}
		slog.Debug("process: sending SIGTERM", "name", name, "pid", entry.cmd.Process.Pid)
		if err := signalGroup(entry.cmd.Process.Pid, syscall.SIGTERM); err != nil {
			r.cleanupPID(name)
			r.forget(name, entry)
			return nil
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if r.finished(entry) {
				r.cleanupPID(name)
				r.forget(name, entry)
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		slog.Warn("process: force killing", "name", name, "pid", entry.cmd.Process.Pid)
		_ = signalGroup(entry.cmd.Process.Pid, syscall.SIGKILL)
		for i := 0; i < 20 && !r.finished(entry); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		r.cleanupPID(name)
		r.forget(name, entry)
		return nil
	}

	pid, err := r.readPID(name)
	if err != nil {
		return err
	}
	if err := signalGroup(pid, syscall.SIGTERM); err != nil {
		r.cleanupPID(name)
		return nil
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			r.cleanupPID(name)
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = signalGroup(pid, syscall.SIGKILL)
	r.cleanupPID(name)
	return nil
}

func (r *localRunner) Restart(ctx context.Context, name string) error {
	if err := r.Stop(ctx, name); err != nil && err != ErrNotRunning {
		return err
	}

	// The caller must call Start again with the stored config
	return nil
}

func (r *localRunner) Status(ctx context.Context, name string) (ProcessState, error) {
	// Check in-memory first; completion belongs to this entry, not the name.
	if entry := r.tracked(name); entry != nil {
		if r.finished(entry) {
			r.cleanupPID(name)
			r.forget(name, entry)
			return StateStopped, nil
		}
		if err := entry.cmd.Process.Signal(syscall.Signal(0)); err == nil {
			return StateRunning, nil
		}
		r.forget(name, entry)
		r.cleanupPID(name)
		return StateStopped, nil
	}

	// Fall back to PID file
	pid, err := r.readPID(name)
	if err != nil {
		return StateStopped, nil // no PID file means stopped
	}

	proc, err := os.FindProcess(pid)
	if err != nil {
		r.cleanupPID(name)
		return StateStopped, nil
	}

	if err := proc.Signal(syscall.Signal(0)); err == nil {
		return StateRunning, nil
	}

	r.cleanupPID(name)
	return StateStopped, nil
}

// readPID reads the PID from the PID file for the named process.
func (r *localRunner) readPID(name string) (int, error) {
	pidFile := filepath.Join(r.pidDir, name+".pid")
	data, err := os.ReadFile(pidFile)
	if err != nil {
		return 0, ErrNotFound
	}

	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		r.cleanupPID(name)
		return 0, ErrNotFound
	}

	return pid, nil
}

// cleanupPID removes the PID file for the named process.
func (r *localRunner) cleanupPID(name string) {
	pidFile := filepath.Join(r.pidDir, name+".pid")
	os.Remove(pidFile)
}

func (r *localRunner) lockFor(name string) *sync.Mutex {
	r.mu.Lock()
	defer r.mu.Unlock()
	mu := r.locks[name]
	if mu == nil {
		mu = &sync.Mutex{}
		r.locks[name] = mu
	}
	return mu
}

func (r *localRunner) tracked(name string) *procEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.procs[name]
}

func (r *localRunner) finished(entry *procEntry) bool {
	select {
	case <-entry.done:
		return true
	default:
		return false
	}
}

func (r *localRunner) forget(name string, entry *procEntry) {
	r.mu.Lock()
	if r.procs[name] == entry {
		delete(r.procs, name)
	}
	r.mu.Unlock()
}

// ensure interface compliance
var _ Runner = (*localRunner)(nil)

// PID returns the pid of the process group leader for a named app. The pid
// file is the durable source; the in-memory tracker is preferred when this
// daemon started the process.
func (r *localRunner) PID(_ context.Context, name string) (int, error) {
	if entry := r.tracked(name); entry != nil {
		if !r.finished(entry) {
			return entry.cmd.Process.Pid, nil
		}
		r.cleanupPID(name)
		r.forget(name, entry)
	}
	raw, err := os.ReadFile(filepath.Join(r.pidDir, name+".pid"))
	if err != nil {
		return 0, ErrNotRunning
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0, ErrNotRunning
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return 0, ErrNotRunning
	}
	return pid, nil
}
