package appctl

import (
	"context"
	"strings"
	"syscall"
	"testing"
)

func TestInstallPackageRejectsUnknownID(t *testing.T) {
	b := newTestBackend(t)
	if _, err := b.InstallPackage(context.Background(), "not-in-catalog"); err == nil {
		t.Fatal("expected unknown package error")
	}
}

func TestInstallPackageUsesCatalogSteps(t *testing.T) {
	b := newTestBackend(t)
	var calls []string
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return "ok", nil
	})
	out, err := b.InstallPackage(context.Background(), "jq")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ok") {
		t.Fatalf("output = %q", out)
	}
	if len(calls) < 2 || !strings.HasPrefix(calls[0], "/usr/bin/apt-get update") {
		t.Fatalf("calls = %#v", calls)
	}
	if !strings.Contains(strings.Join(calls, "\n"), "/usr/bin/apt-get install -y --no-install-recommends jq") {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestDispatchInstallPackage(t *testing.T) {
	b := newTestBackend(t)
	b.SetExec(func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
		return "installed", nil
	})
	resp := b.Dispatch(Request{Method: MethodInstallPackage, PackageID: "jq"})
	if resp.Error != "" || resp.Output == "" {
		t.Fatalf("resp = %+v", resp)
	}
}
