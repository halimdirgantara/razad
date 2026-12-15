package appctl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPromoteAndStartUseFixedPaths(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	if err := b.CreateRelease(testAppID, testDeploymentID); err != nil {
		t.Fatal(err)
	}
	if err := b.Promote(testAppID, testDeploymentID); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	target, err := os.Readlink(b.Paths.current(testAppID))
	if err != nil || target != filepath.Join("releases", testDeploymentID) {
		t.Fatalf("current = %q %v", target, err)
	}

	var calls [][]string
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		calls = append(calls, append([]string{name}, args...))
		return "active", nil
	})
	if err := b.Start(context.Background(), testAppID, testDeploymentID, "node server.js", map[string]string{"APP_ENV": "test"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var run string
	for _, call := range calls {
		if call[0] == "systemd-run" {
			run = strings.Join(call, " ")
		}
	}
	if run == "" {
		t.Fatalf("no systemd-run call: %v", calls)
	}
	for _, want := range []string{"--uid=200001", "--gid=200001", "--working-directory=" + b.Paths.current(testAppID), "EnvironmentFile=" + b.Paths.envFile(testAppID), "/bin/sh -lc node server.js"} {
		if !strings.Contains(run, want) {
			t.Fatalf("systemd-run missing %q: %s", want, run)
		}
	}
	if data, err := os.ReadFile(b.Paths.envFile(testAppID)); err != nil || !strings.Contains(string(data), "APP_ENV='test'") {
		t.Fatalf("env file = %q %v", data, err)
	}
}

func TestRunBuildDropsCredentials(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	if err := b.CreateRelease(testAppID, testDeploymentID); err != nil {
		t.Fatal(err)
	}
	var got *syscall.Credential
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		got = cred
		return "built", nil
	})
	out, exit, err := b.RunBuild(context.Background(), testAppID, testDeploymentID, "npm run build", nil, time.Minute)
	if err != nil || exit != 0 || out != "built" {
		t.Fatalf("RunBuild = %q %d %v", out, exit, err)
	}
	if got == nil || got.Uid != 200001 || got.Gid != 200001 {
		t.Fatalf("credential = %+v", got)
	}
}

func TestStartLegacyImportsWorkdir(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.Paths.appDir(testAppID), "server.js"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	var called bool
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		called = true
		return "active", nil
	})
	if err := b.StartLegacy(context.Background(), testAppID, "node server.js", nil); err != nil {
		t.Fatalf("StartLegacy: %v", err)
	}
	if !called {
		t.Fatal("systemd-run was not called")
	}
	id := legacyReleaseID(testAppID)
	if _, err := os.Stat(filepath.Join(b.Paths.release(testAppID, id), "server.js")); err != nil {
		t.Fatalf("release missing: %v", err)
	}
	// A second start must tolerate the existing current symlink.
	if err := b.StartLegacy(context.Background(), testAppID, "node server.js", nil); err != nil {
		t.Fatalf("second StartLegacy: %v", err)
	}
	target, err := os.Readlink(b.Paths.current(testAppID))
	if err != nil || target != filepath.Join("releases", id) {
		t.Fatalf("current = %q %v", target, err)
	}
}

func TestStartDeploymentImportsStage(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	dep := "0123456789abcdef0123456789abcdef"
	stage := b.Paths.appDir(testAppID) + ".stage-" + dep
	if err := os.MkdirAll(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "index.js"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		return "active", nil
	})
	if err := b.StartDeployment(context.Background(), testAppID, dep, "node index.js", nil); err != nil {
		t.Fatalf("StartDeployment: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(b.Paths.release(testAppID, dep), "index.js")); err != nil || string(data) != "new" {
		t.Fatalf("release file = %q %v", data, err)
	}
	target, err := os.Readlink(b.Paths.current(testAppID))
	if err != nil || target != filepath.Join("releases", dep) {
		t.Fatalf("current = %q %v", target, err)
	}
}

func TestRunBuildLegacyCopiesArtifactsBack(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.Paths.appDir(testAppID), "server.js"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		if cred == nil || cred.Uid != 200001 {
			t.Fatalf("build did not drop credentials: %+v", cred)
		}
		return "built", os.WriteFile(filepath.Join(dir, "built.txt"), []byte("yes"), 0o600)
	})
	out, exit, err := b.RunBuildLegacy(context.Background(), testAppID, "npm run build", nil, time.Minute)
	if err != nil || exit != 0 || out != "built" {
		t.Fatalf("RunBuildLegacy = %q %d %v", out, exit, err)
	}
	if _, err := os.Stat(filepath.Join(b.Paths.appDir(testAppID), "built.txt")); err != nil {
		t.Fatalf("artifact not copied back: %v", err)
	}
}

func TestRunBuildLegacyUsesStage(t *testing.T) {
	b := newTestBackend(t)
	if err := b.Prepare(testAppID); err != nil {
		t.Fatal(err)
	}
	stage := b.Paths.appDir(testAppID) + ".stage-" + testDeploymentID
	if err := os.MkdirAll(stage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "package.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
			t.Fatalf("build did not see staged source: %v", err)
		}
		return "ok", os.WriteFile(filepath.Join(dir, "dist.js"), []byte("x"), 0o600)
	})
	if _, exit, err := b.RunBuildLegacy(context.Background(), testAppID, "npm run build", nil, time.Minute); err != nil || exit != 0 {
		t.Fatalf("build = %d %v", exit, err)
	}
	if _, err := os.Stat(filepath.Join(stage, "dist.js")); err != nil {
		t.Fatalf("stage artifact missing: %v", err)
	}
}

func TestWriteEnvFileRejectsSymlink(t *testing.T) {
	b := newTestBackend(t)
	dir := filepath.Dir(b.Paths.envFile(testAppID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, b.Paths.envFile(testAppID)); err != nil {
		t.Fatal(err)
	}
	if err := writeEnvFile(b.Paths.envFile(testAppID), map[string]string{"A": "1"}); err == nil {
		t.Fatal("expected symlink rejection")
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Fatalf("target changed to %q", got)
	}
}

func TestRunBuildUnitSetsResourceLimits(t *testing.T) {
	b := newTestBackend(t)
	var got []string
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		if strings.HasSuffix(name, "systemd-run") {
			got = append([]string(nil), args...)
		}
		return "ok", nil
	})
	if _, err := b.runBuildUnit(context.Background(), "/tmp", &syscall.Credential{Uid: 1, Gid: 1}, []string{"PORT=3000"}, "echo ok", 90*time.Second); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(got, " ")
	for _, want := range []string{
		"MemoryMax=2G", "TasksMax=512", "CPUQuota=200%", "RuntimeMaxSec=90",
		"KillMode=control-group", "ProtectSystem=strict", "ProtectHome=true",
		"PrivateTmp=true", "ReadWritePaths=/tmp", "PORT=3000",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("systemd-run args missing %q: %v", want, got)
		}
	}
}
