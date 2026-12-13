package app

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestBuildEnvironmentIsMinimal(t *testing.T) {
	t.Setenv("RAZAD_TEST_SECRET", "must-not-leak")
	svc, _ := setupUploadTest(t)

	out, err := svc.runCommand(context.Background(), "env", t.TempDir(), nil)
	if err != nil {
		t.Fatalf("runCommand: %v", err)
	}
	if strings.Contains(out, "RAZAD_TEST_SECRET") || strings.Contains(out, "must-not-leak") {
		t.Fatalf("build inherited the daemon environment:\n%s", out)
	}
	if !strings.Contains(out, "PATH=") {
		t.Fatalf("minimal environment is missing PATH:\n%s", out)
	}
}

func TestBuildOutputRedactsGitToken(t *testing.T) {
	svc, _ := setupUploadTest(t)
	svc.SetGitToken("ghp_build_secret")

	out, err := svc.runCommand(context.Background(), "printf ghp_build_secret", t.TempDir(), nil)
	if err != nil {
		t.Fatalf("runCommand: %v", err)
	}
	if strings.Contains(out, "ghp_build_secret") {
		t.Fatalf("token leaked in build output: %q", out)
	}
	if !strings.Contains(out, "***") {
		t.Fatalf("token was not redacted: %q", out)
	}
}

func TestMigrateEnvironmentIsMinimal(t *testing.T) {
	t.Setenv("RAZAD_TEST_SECRET", "must-not-leak")
	svc, _ := setupUploadTest(t)
	dir := t.TempDir()
	php := dir + "/php"
	if err := os.WriteFile(php, []byte("#!/bin/sh\nenv\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := svc.migrateLaravel(context.Background(), dir, php, nil)
	if err != nil {
		t.Fatalf("migrateLaravel: %v", err)
	}
	if strings.Contains(out, "RAZAD_TEST_SECRET") || strings.Contains(out, "must-not-leak") {
		t.Fatalf("migrate inherited the daemon environment:\n%s", out)
	}
}
