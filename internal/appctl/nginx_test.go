package appctl

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestApplyProxyRestoresBackupWhenReloadFails(t *testing.T) {
	b := newTestBackend(t)
	b.NginxDir = t.TempDir()
	enabled := filepath.Join(b.NginxDir, "sites-enabled", "org-1--app.conf")
	if err := os.MkdirAll(filepath.Dir(enabled), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(enabled, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "-s" {
			return "", errors.New("reload failed")
		}
		return "", nil
	})
	err := b.ApplyProxy("org-1--app", "server {\n    listen 80;\n    server_name example.com;\n}")
	if err == nil {
		t.Fatal("expected reload error")
	}
	got, err := os.ReadFile(enabled)
	if err != nil || string(got) != "old" {
		t.Fatalf("enabled = %q %v, want old", got, err)
	}
}

func TestProxyStemRejectsPaths(t *testing.T) {
	b := newTestBackend(t)
	b.NginxDir = t.TempDir()
	for _, stem := range []string{"../etc/passwd", "org/one", "Org"} {
		if err := b.ApplyProxy(stem, "server {}"); err == nil {
			t.Fatalf("stem %q accepted", stem)
		}
	}
}

func TestDispatchProxyApply(t *testing.T) {
	b := newTestBackend(t)
	b.NginxDir = t.TempDir()
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		return "", nil
	})
	resp := b.Dispatch(Request{Method: MethodProxyApply, Stem: "org-1--dispatch", Config: "server {\n    listen 80;\n    server_name example.com;\n}"})
	if resp.Error != "" {
		t.Fatalf("dispatch error = %s", resp.Error)
	}
	if _, err := os.Stat(filepath.Join(b.NginxDir, "sites-enabled", "org-1--dispatch.conf")); err != nil {
		t.Fatal(err)
	}
}

func TestProxyConfigRejectsDangerousDirectives(t *testing.T) {
	for _, cfg := range []string{
		"server {\n    include /etc/shadow;\n}",
		"server {\n    root /etc;\n}",
		"server {\n    load_module /tmp/x.so;\n}",
		"server {\n    ssl_certificate /etc/shadow;\n}",
	} {
		if err := validateProxyConfig(cfg); err == nil {
			t.Fatalf("accepted dangerous config %q", cfg)
		}
	}
}
