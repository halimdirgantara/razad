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
type localRunner struct {
	dataDir string
	pidDir  string
	mu      sync.Mutex
	procs   map[string]*exec.Cmd // in-memory tracker for active processes
	done    map[string]bool      // written by Wait, read under mu
}

func newLocalRunner(dataDir string) *localRunner {
	pidDir := filepath.Join(dataDir, "pids")
	return &localRunner{
		dataDir: dataDir,
		pidDir:  pidDir,
		procs:   make(map[string]*exec.Cmd),
		done:    make(map[string]bool),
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

func (r *localRunner) Start(ctx context.Context, name, command string, env []string, workDir string) error {
	// Ensure PID directory exists
	if err := os.MkdirAll(r.pidDir, 0755); err != nil {
		return fmt.Errorf("process: create pid dir: %w", err)
	}

	// Check if already running
	state, _ := r.Status(ctx, name)
	if state == StateRunning {
		return nil // already running — idempotent
	}

	if command == "" {
		return fmt.Errorf("%w: empty command for %s", ErrStartFailed, name)
	}

	// Execute via the shell so user-provided commands can use operators such as
	// &&, ||, redirects, variable expansion, and quoted arguments.
	// Sengaja tidak memakai ctx permintaan: kalau handler selesai, ctx dibatalkan
	// dan exec.CommandContext langsung membunuh proses aplikasi. Umur proses
	// diatur oleh Stop, bukan oleh request HTTP yang memulainya.
	cmd := exec.CommandContext(context.Background(), "/bin/sh", "-lc", command)
	// Grup proses sendiri: anak dari shell (node, npm, dsb) harus ikut mati saat
	// stop, kalau tidak port tetap dipegang dan deploy berikutnya gagal start.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Dir = workDir
	cmd.Env = lingkunganAplikasi(workDir, env)

	// Capture stdout/stderr to app log file
	logDir := filepath.Join(r.dataDir, "logs", name)
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return fmt.Errorf("process: create log dir: %w", err)
	}

	logFile := filepath.Join(logDir, "output.log")
	f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return fmt.Errorf("process: open log file: %w", err)
	}

	cmd.Stdout = f
	cmd.Stderr = f

	// Start the process
	if err := cmd.Start(); err != nil {
		f.Close()
		return fmt.Errorf("%w: %v", ErrStartFailed, err)
	}

	// Write PID file
	pidFile := filepath.Join(r.pidDir, name+".pid")
	if err := os.WriteFile(pidFile, []byte(fmt.Sprintf("%d", cmd.Process.Pid)), 0644); err != nil {
		slog.Warn("process: failed to write pid file", "name", name, "error", err)
	}

	// Track in memory and reap the process in the background so exited children
	// do not linger as zombies and Status can observe ProcessState.
	r.mu.Lock()
	r.procs[name] = cmd
	r.done[name] = false
	r.mu.Unlock()
	go func(name string, cmd *exec.Cmd, logFile *os.File) {
		defer logFile.Close()
		_ = cmd.Wait()
		r.mu.Lock()
		r.done[name] = true
		r.mu.Unlock()
	}(name, cmd, f)

	slog.Info("process started", "name", name, "pid", cmd.Process.Pid, "workDir", workDir)
	return nil
}

func (r *localRunner) Stop(ctx context.Context, name string) error {
	if cmd := r.tracked(name); cmd != nil {
		if r.isDone(name) {
			r.cleanupPID(name)
			r.forget(name)
			return nil
		}
		slog.Debug("process: sending SIGTERM", "name", name, "pid", cmd.Process.Pid)
		if err := signalGroup(cmd.Process.Pid, syscall.SIGTERM); err != nil {
			r.cleanupPID(name)
			r.forget(name)
			return nil
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if r.isDone(name) {
				r.cleanupPID(name)
				r.forget(name)
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		slog.Warn("process: force killing", "name", name, "pid", cmd.Process.Pid)
		_ = signalGroup(cmd.Process.Pid, syscall.SIGKILL)
		for i := 0; i < 20; i++ {
			if r.isDone(name) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		r.cleanupPID(name)
		r.forget(name)
		return nil
	}

	pid, err := r.readPID(name)
	if err != nil {
		return err
	}

	proc, err := os.FindProcess(pid)
	if err != nil {
		r.cleanupPID(name)
		return nil
	}

	if err := signalGroup(pid, syscall.SIGTERM); err != nil {
		r.cleanupPID(name)
		return nil
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := proc.Signal(syscall.Signal(0)); err != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = signalGroup(pid, syscall.SIGKILL)
	r.cleanupPID(name)
	delete(r.procs, name)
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
	// Check in-memory first
	if cmd := r.tracked(name); cmd != nil {
		if r.isDone(name) {
			r.cleanupPID(name)
			r.forget(name)
			return StateStopped, nil
		}
		// Signal 0 checks if process exists.
		if err := cmd.Process.Signal(syscall.Signal(0)); err == nil {
			return StateRunning, nil
		}
		r.forget(name)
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

func (r *localRunner) tracked(name string) *exec.Cmd {
	r.mu.Lock()
	defer r.mu.Unlock()
	cmd := r.procs[name]
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd
}

func (r *localRunner) isDone(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.done[name]
}

func (r *localRunner) forget(name string) {
	r.mu.Lock()
	delete(r.procs, name)
	delete(r.done, name)
	r.mu.Unlock()
}

// ensure interface compliance
var _ Runner = (*localRunner)(nil)

// PID returns the pid of the process group leader for a named app. The pid
// file is the durable source; the in-memory tracker is preferred when this
// daemon started the process.
func (r *localRunner) PID(_ context.Context, name string) (int, error) {
	if cmd := r.tracked(name); cmd != nil {
		if !r.isDone(name) {
			return cmd.Process.Pid, nil
		}
		r.cleanupPID(name)
		r.forget(name)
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
