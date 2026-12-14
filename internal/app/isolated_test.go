package app

import (
	"context"
	"testing"

	"github.com/razad/razad/internal/process"
)

type isolatedFake struct {
	command string
	called  bool
}

func (f *isolatedFake) Start(context.Context, string, string, []string, string) error { return nil }
func (f *isolatedFake) Stop(context.Context, string) error                            { return nil }
func (f *isolatedFake) Restart(context.Context, string) error                         { return nil }
func (f *isolatedFake) Status(context.Context, string) (process.ProcessState, error) {
	return process.StateStopped, nil
}
func (f *isolatedFake) PID(context.Context, string) (int, error) { return 0, process.ErrNotRunning }
func (f *isolatedFake) RunIsolated(_ context.Context, _ string, command string, _ []string) (string, error) {
	f.called = true
	f.command = command
	return "isolated output", nil
}

func TestRunCommandForUsesIsolatedRunner(t *testing.T) {
	fake := &isolatedFake{}
	svc := setupTestService(t)
	svc.proc = fake
	out, err := svc.runCommandFor(context.Background(), "0123456789abcdef0123456789abcdef", "npm run build", t.TempDir(), nil)
	if err != nil || out != "isolated output" || !fake.called || fake.command != "npm run build" {
		t.Fatalf("out=%q err=%v called=%v command=%q", out, err, fake.called, fake.command)
	}
}
