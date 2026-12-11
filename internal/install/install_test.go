package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultOptions(t *testing.T) {
	o := DefaultOptions()
	if err := o.Validate(); err != nil {
		t.Fatalf("defaults should be valid: %v", err)
	}
	if o.ServiceName == "" {
		t.Error("ServiceName should be set")
	}
	if o.User == "" || o.Group == "" {
		t.Error("User/Group should be set")
	}
}

func TestSystemdUnitContainsExpectedFields(t *testing.T) {
	o := DefaultOptions()
	o.BinaryPath = "/usr/local/bin/razad-daemon"
	o.ConfigPath = "/etc/razad/razad.yaml"
	unit := SystemdUnit(o)

	for _, want := range []string{
		"[Unit]",
		"[Service]",
		"[Install]",
		"ExecStart=/usr/local/bin/razad-daemon",
		"User=razad",
		"Group=razad",
		"Restart=on-failure",
		"ProtectSystem=strict",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("systemd unit missing %q", want)
		}
	}
}

func TestConfigYAMLContainsExpectedFields(t *testing.T) {
	o := DefaultOptions()
	cfg := ConfigYAML(o)
	for _, want := range []string{
		"mode: self-hosted",
		"port: 8080",
		"database:",
		"driver:",
		"auto_migrate:",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config missing %q", want)
		}
	}
}

func TestValidateRejectsInvalidPort(t *testing.T) {
	o := DefaultOptions()
	o.Port = 0
	if err := o.Validate(); err == nil {
		t.Error("expected error for port=0")
	}
	o.Port = 70000
	if err := o.Validate(); err == nil {
		t.Error("expected error for port=70000")
	}
}

func TestValidateRejectsInvalidDriver(t *testing.T) {
	o := DefaultOptions()
	o.DBDriver = "oracle"
	if err := o.Validate(); err == nil {
		t.Error("expected error for invalid driver")
	}
}

func TestValidateRejectsEmptyDataDir(t *testing.T) {
	o := DefaultOptions()
	o.DataDir = ""
	if err := o.Validate(); err == nil {
		t.Error("expected error for empty DataDir")
	}
}

func TestEnsureDirectoriesIsIdempotent(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only behavior")
	}
	dir := t.TempDir()
	o := Options{
		DataDir:    filepath.Join(dir, "data"),
		ConfigPath: filepath.Join(dir, "etc", "razad.yaml"),
		User:       "nobody",
		Group:      "nogroup",
	}
	if err := EnsureDirectories(o); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if err := EnsureDirectories(o); err != nil {
		t.Fatalf("second call: %v", err)
	}
	if _, err := os.Stat(o.DataDir); err != nil {
		t.Errorf("data dir not created: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(o.ConfigPath)); err != nil {
		t.Errorf("config dir not created: %v", err)
	}
}

func TestWriteConfigFile(t *testing.T) {
	dir := t.TempDir()
	o := DefaultOptions()
	o.DataDir = filepath.Join(dir, "data")
	o.ConfigPath = filepath.Join(dir, "etc", "razad.yaml")
	if err := WriteConfigFile(o); err != nil {
		t.Fatalf("WriteConfigFile: %v", err)
	}
	data, err := os.ReadFile(o.ConfigPath)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "port: 8080") {
		t.Errorf("config file missing port: %s", string(data))
	}
}

func TestIsInstalledOnCleanSystem(t *testing.T) {
	// Just verify it does not panic and returns a bool.
	_ = IsInstalled("razad-definitely-not-installed-" + t.Name())
}

func TestDetectEnvironmentFallsBackToUserHome(t *testing.T) {
	o := DetectEnvironment()
	if o.DataDir == "" {
		t.Error("DetectEnvironment should always return a DataDir")
	}
	if o.Port < 1 || o.Port > 65535 {
		t.Errorf("DetectEnvironment returned invalid port: %d", o.Port)
	}
}
