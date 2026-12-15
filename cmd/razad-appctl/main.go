package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/razad/razad/internal/appctl"
)

func main() {
	root := flag.String("root", "/var/lib/razad", "fixed data root; must match RAZAD_DATA_DIR")
	socket := flag.String("socket", "/run/razad/appctl.sock", "root-owned Unix socket")
	nginxDir := flag.String("nginx", "/etc/nginx", "nginx configuration root")
	flag.Parse()

	if os.Geteuid() != 0 {
		slog.Error("razad-appctl must run as root")
		os.Exit(1)
	}
	cfg := appctl.Config{Root: *root, Socket: *socket, DaemonUID: 1}
	if err := cfg.Validate(); err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	backend, err := appctl.NewBackend(*root, appctl.OSUserManager{})
	if err != nil {
		slog.Error("initialize backend", "error", err)
		os.Exit(1)
	}
	backend.NginxDir = *nginxDir
	if account, err := user.Lookup("razad"); err == nil {
		if uid, err := strconv.Atoi(account.Uid); err == nil {
			backend.DaemonUID = uid
		}
	}
	if group, err := user.LookupGroup("razad"); err == nil {
		if gid, err := strconv.Atoi(group.Gid); err == nil {
			backend.RazadGID = gid
		}
	}
	if account, err := user.Lookup("razad-db"); err == nil {
		if uid, err := strconv.Atoi(account.Uid); err == nil {
			backend.DBUID = uid
		}
	}
	if group, err := user.LookupGroup("razad-db"); err == nil {
		if gid, err := strconv.Atoi(group.Gid); err == nil {
			backend.DBGID = gid
		}
	}
	if err := os.MkdirAll(filepath.Dir(*socket), 0o755); err != nil {
		slog.Error("create socket directory", "error", err)
		os.Exit(1)
	}
	_ = syscall.Umask(0o007)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	slog.Info("razad-appctl listening", "socket", *socket, "root", *root)
	if err := appctl.ServeUnix(ctx, *socket, backend.Dispatch); err != nil && ctx.Err() == nil {
		slog.Error("serve", "error", err)
		os.Exit(1)
	}
}
