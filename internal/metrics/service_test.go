package metrics

import (
	"context"
	"os"
	"testing"

	"github.com/razad/razad/internal/process"
)

type fakeRunner struct {
	pid int
	err error
}

func (f *fakeRunner) Start(context.Context, string, string, []string, string) error { return nil }
func (f *fakeRunner) Stop(context.Context, string) error                            { return nil }
func (f *fakeRunner) Restart(context.Context, string) error                         { return nil }
func (f *fakeRunner) Status(context.Context, string) (process.ProcessState, error) {
	if f.err != nil {
		return process.StateUnknown, f.err
	}
	return process.StateRunning, nil
}
func (f *fakeRunner) PID(context.Context, string) (int, error) { return f.pid, f.err }

func TestParseStatHandlesParensInComm(t *testing.T) {
	// A process named "web (prod) worker" contains a space and parentheses.
	raw := []byte("4242 (web (prod) worker) S 1 4242 4242 0 -1 4194560 100 0 0 0 12 8 0 0 20 0 3 0 999 123456 789 18446744073709551615 0 0 0 0 0 0")
	st, err := parseStat(raw)
	if err != nil {
		t.Fatalf("parseStat: %v", err)
	}
	if st.pid != 4242 || st.pgrp != 4242 {
		t.Fatalf("pid/pgrp = %d/%d", st.pid, st.pgrp)
	}
	if st.ticks != 20 {
		t.Fatalf("ticks = %d, want 20", st.ticks)
	}
	if st.rssPages != 789 {
		t.Fatalf("rssPages = %d, want 789", st.rssPages)
	}
}

func TestHumanBytes(t *testing.T) {
	cases := map[uint64]string{
		512:                    "512 B",
		1536:                   "1.5 KB",
		5 * 1024 * 1024:        "5.0 MB",
		3 * 1024 * 1024 * 1024: "3.0 GB",
	}
	for in, want := range cases {
		if got := humanBytes(in); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestAppSamplesOwnProcessGroup(t *testing.T) {
	svc := New(&fakeRunner{pid: os.Getpid()})
	snap := svc.App(context.Background(), "app-1")
	if !snap.Available {
		t.Fatalf("expected available, got %+v", snap)
	}
	if snap.PID != os.Getpid() || snap.Processes < 1 {
		t.Fatalf("bad process count: %+v", snap)
	}
	if snap.MemoryBytes == 0 || snap.MemoryHuman == "" {
		t.Fatalf("memory missing: %+v", snap)
	}
	if snap.CPUPercent < 0 {
		t.Fatalf("cpu negative: %+v", snap)
	}
}

func TestAppReportsStoppedProcess(t *testing.T) {
	svc := New(&fakeRunner{err: process.ErrNotRunning})
	snap := svc.App(context.Background(), "app-2")
	if snap.Available || snap.Reason != "not running" {
		t.Fatalf("snapshot = %+v", snap)
	}
}
