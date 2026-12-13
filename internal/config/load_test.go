package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReadsYAMLThenEnvOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "razad.yaml")
	body := "host: 0.0.0.0\nport: 8090\ndata_dir: /tmp/razad-test\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Setenv("RAZAD_CONFIG", path)
	t.Setenv("RAZAD_PORT", "8095")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Host != "0.0.0.0" {
		t.Fatalf("host from file not applied: %q", cfg.Host)
	}
	if cfg.Port != 8095 {
		t.Fatalf("env must override the file: %d", cfg.Port)
	}
	if cfg.DataDir != "/tmp/razad-test" {
		t.Fatalf("data dir from file not applied: %q", cfg.DataDir)
	}
	if cfg.Database.DSN != "/tmp/razad-test/razad.db" {
		t.Fatalf("default dsn not derived: %q", cfg.Database.DSN)
	}
}

func TestLoadRejectsMissingConfigFile(t *testing.T) {
	t.Setenv("RAZAD_CONFIG", filepath.Join(t.TempDir(), "absent.yaml"))
	if _, err := Load(); err == nil {
		t.Fatal("a named but missing config file must be an error")
	}
}

func TestLoadReadsGitTokenFromEnv(t *testing.T) {
	t.Setenv("RAZAD_GIT_TOKEN", "ghp_test")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GitToken != "ghp_test" {
		t.Fatalf("git token env not applied: %q", cfg.GitToken)
	}
}
