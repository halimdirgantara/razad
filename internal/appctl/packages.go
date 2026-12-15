package appctl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/razad/razad/internal/catalog"
)

const maxInstallOutput = 64 << 10

// InstallPackage runs the fixed catalog steps for one package ID. It never
// accepts a package name or command from the caller. Only one install can run
// at a time; package services are disabled so they do not bind default ports.
func (b *Backend) InstallPackage(ctx context.Context, packageID string) (string, error) {
	entry, ok := catalog.Find(packageID)
	if !ok {
		return "", fmt.Errorf("appctl: unknown package")
	}
	lockPath := filepath.Join(b.Paths.rootDir(), ".install.lock")
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", fmt.Errorf("appctl: install lock: %w", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return "", fmt.Errorf("appctl: another install is running")
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)

	restorePolicy := installPolicyRC()
	defer restorePolicy()

	env := []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"DEBIAN_FRONTEND=noninteractive",
		"NEEDRESTART_MODE=a",
		"APT_LISTCHANGES_FRONTEND=none",
	}
	for _, service := range entry.Services {
		// Mask before apt runs so post-install scripts cannot bind the
		// distribution's default port. Razad starts engines through its own
		// per-instance units instead.
		out, _ := b.run(ctx, "", nil, env, "systemctl", "mask", "--now", service)
		_ = out
	}
	var output strings.Builder
	appendOutput := func(chunk string) {
		if output.Len() >= maxInstallOutput {
			return
		}
		remain := maxInstallOutput - output.Len()
		if len(chunk) > remain {
			chunk = chunk[:remain]
		}
		output.WriteString(chunk)
	}
	for _, step := range entry.Steps {
		if len(step) == 0 {
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		out, err := b.run(runCtx, "", nil, env, step[0], step[1:]...)
		cancel()
		appendOutput(out)
		if err != nil {
			return output.String(), fmt.Errorf("appctl: install %s: %w", entry.ID, err)
		}
	}
	for _, service := range entry.Services {
		out, _ := b.run(ctx, "", nil, env, "systemctl", "disable", "--now", service)
		appendOutput(out)
	}
	return output.String(), nil
}

// installPolicyRC temporarily prevents apt post-install scripts from starting
// services. An existing administrator policy is left untouched.
func installPolicyRC() func() {
	if os.Geteuid() != 0 {
		return func() {}
	}
	path := "/usr/sbin/policy-rc.d"
	if _, err := os.Stat(path); err == nil {
		return func() {}
	}
	const body = "#!/bin/sh\nexit 101\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		return func() {}
	}
	return func() { _ = os.Remove(path) }
}
