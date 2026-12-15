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

func (b *Backend) StartService(ctx context.Context, id, command string, env map[string]string) error {
	if !appIDPattern.MatchString(id) {
		return fmt.Errorf("appctl: invalid service id")
	}
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("appctl: service command is required")
	}
	dir := b.serviceDir(id)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: service directory does not exist")
	}
	unit := b.serviceUnitName(id)
	_, _ = b.run(ctx, "", nil, nil, "systemctl", "stop", unit)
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
		"--uid=" + strconv.Itoa(b.DaemonUID),
		"--gid=" + strconv.Itoa(b.RazadGID),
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

func (b *Backend) StopService(ctx context.Context, id string) error {
	if !appIDPattern.MatchString(id) {
		return fmt.Errorf("appctl: invalid service id")
	}
	_, err := b.run(ctx, "", nil, nil, "systemctl", "stop", b.serviceUnitName(id))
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
