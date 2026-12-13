package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureSecretKeyCreatesAndReuses(t *testing.T) {
	dir := t.TempDir()
	first, err := EnsureSecretKey(dir, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(first) != 64 {
		t.Fatalf("expected a 32-byte hex key, got %d chars", len(first))
	}
	info, err := os.Stat(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("secret.key must be 0600, got %o", info.Mode().Perm())
	}
	second, err := EnsureSecretKey(dir, "")
	if err != nil || second != first {
		t.Fatalf("second call must reuse the key: %q %v", second, err)
	}
}

func TestEnsureSecretKeyPrefersConfigured(t *testing.T) {
	dir := t.TempDir()
	key, err := EnsureSecretKey(dir, "configured-key-32-bytes-long-0000")
	if err != nil || key != "configured-key-32-bytes-long-0000" {
		t.Fatalf("configured key must win: %q %v", key, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "secret.key")); !os.IsNotExist(err) {
		t.Fatalf("must not create a file when configured")
	}
}
