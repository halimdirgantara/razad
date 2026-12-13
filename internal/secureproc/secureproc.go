// Package secureproc contains process-level hardening for the daemon.
package secureproc

import (
	"syscall"
)

// PR_SET_DUMPABLE is prctl(2) option 4. Setting it to 0 makes /proc/<pid>/
// environ and other sensitive procfs files unreadable to same-UID processes.
// App code still runs under the daemon UID until C-1 lands, so this closes the
// /proc side channel even though the filesystem permissions do not.
const prSetDumpable = 4

// NonDumpable disables core dumps and same-UID procfs inspection for this
// process. It does not affect child processes after exec.
func NonDumpable() error {
	_, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetDumpable, 0, 0, 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
