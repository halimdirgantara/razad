package appctl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Service units are for Razad-managed database engines. They run as the razad
// user (the owner of the private data directories) under a separate unit name.
func (b *Backend) serviceUnitName(id string) string { return "razad-db-" + id[:16] }

func (b *Backend) serviceDir(id string) string {
	return filepath.Join(b.Paths.rootDir(), "databases", id)
}

func (b *Backend) StartService(ctx context.Context, id, command string, env map[string]string, port int, engine string) error {
	if !appIDPattern.MatchString(id) {
		return fmt.Errorf("appctl: invalid service id")
	}
	if strings.TrimSpace(command) == "" || port < 1 || port > 65535 {
		return fmt.Errorf("appctl: service command and port are required")
	}
	switch engine {
	case "postgresql", "mysql", "redis", "mongodb":
	default:
		return fmt.Errorf("appctl: invalid service engine")
	}
	dir := b.serviceDir(id)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: service directory does not exist")
	}
	unit := b.serviceUnitName(id)
	if err := b.ensureDBPortSet(ctx); err != nil {
		return err
	}
	if _, err := b.run(ctx, "", nil, nil, "nft", "add", "element", "inet", "razad", "db_ports", "{", strconv.Itoa(port), "}"); err != nil {
		return fmt.Errorf("appctl: register database port: %w", err)
	}
	_, _ = b.run(ctx, "", nil, nil, "systemctl", "stop", unit)
	dbUID, dbGID := b.DaemonUID, b.RazadGID
	if b.DBUID > 0 && b.DBGID > 0 {
		dbUID, dbGID = b.DBUID, b.DBGID
	}
	if manager, ok := b.Users.(interface {
		EnsureDB(string) (int, int, error)
	}); ok {
		if uid, gid, err := manager.EnsureDB(id); err == nil {
			dbUID, dbGID = uid, gid
		}
	}
	runDir := filepath.Join(dir, "run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return fmt.Errorf("appctl: create run dir: %w", err)
	}
	if err := b.shareTreeWithGroup(dir, runDir, dbUID, dbGID); err != nil {
		return err
	}
	args := []string{
		"--unit=" + unit,
		"--collect",
		"--property=KillMode=control-group",
		"--property=TimeoutStopSec=10",
		"--property=NoNewPrivileges=yes",
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=true",
		"--property=PrivateTmp=true",
		"--property=MemoryMax=1G",
		"--property=TasksMax=256",
		"--property=ReadWritePaths=" + dir,
		"--uid=" + strconv.Itoa(dbUID),
		"--gid=" + strconv.Itoa(dbGID),
		"--working-directory=" + dir,
		"--setenv=HOME=" + dir,
		"--setenv=PWD=" + dir,
	}
	for key, value := range env {
		if strings.HasPrefix(key, "RAZAD_") || key == "" || strings.ContainsAny(key+value, "\n\r\x00") {
			continue
		}
		args = append(args, "--setenv="+key+"="+value)
	}
	args = append(args, "--", "/bin/sh", "-lc", command)
	out, err := b.run(ctx, "", nil, nil, "/usr/bin/systemd-run", args...)
	if err != nil {
		return fmt.Errorf("appctl: start service: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func (b *Backend) StopService(ctx context.Context, id string, port int) error {
	if !appIDPattern.MatchString(id) {
		return fmt.Errorf("appctl: invalid service id")
	}
	_, err := b.run(ctx, "", nil, nil, "systemctl", "stop", b.serviceUnitName(id))
	if port > 0 {
		_, _ = b.run(ctx, "", nil, nil, "nft", "delete", "element", "inet", "razad", "db_ports", "{", strconv.Itoa(port), "}")
	}
	return err
}

func (b *Backend) StatusService(ctx context.Context, id string) (string, error) {
	if !appIDPattern.MatchString(id) {
		return "", fmt.Errorf("appctl: invalid service id")
	}
	out, err := b.run(ctx, "", nil, nil, "systemctl", "is-active", b.serviceUnitName(id))
	state := strings.TrimSpace(out)
	if state == "" && err != nil {
		return "unknown", err
	}
	return state, nil
}

func (b *Backend) PIDService(ctx context.Context, id string) (int, error) {
	if !appIDPattern.MatchString(id) {
		return 0, fmt.Errorf("appctl: invalid service id")
	}
	out, err := b.run(ctx, "", nil, nil, "systemctl", "show", "-p", "MainPID", "--value", b.serviceUnitName(id))
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("appctl: service not running")
	}
	return pid, nil
}

var _ = time.Second

// shareTreeWithGroup gives the database user group read/write access without
// taking ownership away from the daemon, so redeploys can still rewrite config.
func (b *Backend) shareTreeWithGroup(root, runDir string, uid, gid int) error {
	parent := filepath.Dir(root)
	if err := os.Lchown(parent, -1, 0); err != nil {
		return err
	}
	if err := os.Chmod(parent, 0o711); err != nil {
		return err
	}
	if err := os.Lchown(root, -1, gid); err != nil {
		return err
	}
	if err := os.Chmod(root, 0o750); err != nil {
		return err
	}
	// Config files stay owned by the daemon but readable by the instance group.
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if err := os.Lchown(path, -1, gid); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o640); err != nil {
			return err
		}
	}
	// Runtime data belongs to the instance user: PostgreSQL refuses group-writable
	// data directories, and MySQL/MongoDB need to create their own files.
	dataDir := filepath.Join(root, "data")
	if err := os.Lchown(dataDir, uid, gid); err != nil {
		return err
	}
	if err := filepath.WalkDir(dataDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if err := os.Lchown(path, uid, gid); err != nil {
			return err
		}
		if entry.IsDir() {
			return os.Chmod(path, 0o700)
		}
		return os.Chmod(path, 0o600)
	}); err != nil {
		return err
	}
	if err := os.Lchown(runDir, uid, gid); err != nil {
		return err
	}
	return os.Chmod(runDir, 0o700)
}

func (b *Backend) RemoveService(ctx context.Context, id string, port int) error {
	if !appIDPattern.MatchString(id) {
		return fmt.Errorf("appctl: invalid service id")
	}
	_, _ = b.run(ctx, "", nil, nil, "systemctl", "stop", b.serviceUnitName(id))
	if port > 0 {
		_, _ = b.run(ctx, "", nil, nil, "nft", "delete", "element", "inet", "razad", "db_ports", "{", strconv.Itoa(port), "}")
	}
	if err := os.RemoveAll(b.serviceDir(id)); err != nil {
		return fmt.Errorf("appctl: remove service dir: %w", err)
	}
	if manager, ok := b.Users.(interface{ RemoveDB(string) error }); ok {
		_ = manager.RemoveDB(id)
	}
	return nil
}
