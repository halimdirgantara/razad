package secureproc

import (
	"os"
	"testing"
)

func TestNonDumpableHidesEnviron(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can still read /proc after PR_SET_DUMPABLE=0")
	}
	if err := NonDumpable(); err != nil {
		t.Fatalf("NonDumpable: %v", err)
	}
	if _, err := os.ReadFile("/proc/self/environ"); err == nil {
		t.Fatal("/proc/self/environ is still readable")
	}
}
