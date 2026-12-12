// Package metrics reports live CPU and memory usage for the processes Razad
// runs. It reads /proc directly, so it needs no agent and no extra dependency.
package metrics

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/razad/razad/internal/process"
)

// clkTck is the kernel's USER_HZ. Linux exposes getconf CLK_TCK = 100 on every
// architecture Razad ships for; /proc/<pid>/stat counts in those ticks.
const clkTck = 100

// sampleWindow is how long the two samples are spaced. 100 ms keeps the handler
// responsive while giving a CPU number that is not dominated by one scheduler
// slice.
const sampleWindow = 100 * time.Millisecond

// Snapshot is one reading for an app.
type Snapshot struct {
	AppID       string    `json:"app_id"`
	Available   bool      `json:"available"`
	Reason      string    `json:"reason,omitempty"`
	PID         int       `json:"pid,omitempty"`
	Processes   int       `json:"processes"`
	CPUPercent  float64   `json:"cpu_percent"`
	MemoryBytes uint64    `json:"memory_bytes"`
	MemoryHuman string    `json:"memory_human"`
	SampledAt   time.Time `json:"sampled_at"`
}

// Service samples app process groups through the process runner.
type Service struct {
	runner process.Runner
}

// New creates a metrics service.
func New(runner process.Runner) *Service {
	return &Service{runner: runner}
}

// App samples the process group of one app. The group leader is the pid the
// runner reports; every process sharing its process group is summed, because a
// start command like `npm start` leaves the real server in a child.
func (s *Service) App(ctx context.Context, appID string) Snapshot {
	now := time.Now()
	snap := Snapshot{AppID: appID, SampledAt: now}
	pid, err := s.runner.PID(ctx, appID)
	if err != nil || pid <= 0 {
		snap.Reason = "not running"
		return snap
	}
	snap.PID = pid

	first, err := groupUsage(pid)
	if err != nil {
		snap.Reason = "process not readable"
		return snap
	}
	time.Sleep(sampleWindow)
	second, err := groupUsage(pid)
	if err != nil {
		snap.Reason = "process exited"
		snap.MemoryBytes = first.rss
		snap.MemoryHuman = humanBytes(first.rss)
		return snap
	}

	elapsed := second.at.Sub(first.at).Seconds()
	cpu := 0.0
	if elapsed > 0 && second.ticks >= first.ticks {
		cpu = float64(second.ticks-first.ticks) / clkTck / elapsed * 100
	}
	if max := float64(runtime.NumCPU()) * 100; cpu > max {
		cpu = max
	}
	snap.Available = true
	snap.Processes = second.procs
	snap.CPUPercent = round1(cpu)
	snap.MemoryBytes = second.rss
	snap.MemoryHuman = humanBytes(second.rss)
	snap.SampledAt = second.at
	return snap
}

type usage struct {
	ticks uint64
	rss   uint64
	procs int
	at    time.Time
}

// groupUsage sums CPU ticks and resident memory for a process group.
func groupUsage(rootPID int) (usage, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return usage{}, err
	}
	out := usage{at: time.Now()}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		stat, err := parseStat(raw)
		if err != nil {
			continue
		}
		if stat.pid != rootPID && stat.pgrp != rootPID {
			continue
		}
		out.ticks += stat.ticks
		out.procs++
		out.rss += residentBytes(pid, stat.rssPages)
	}
	if out.procs == 0 {
		return usage{}, fmt.Errorf("metrics: no process for pid %d", rootPID)
	}
	return out, nil
}

type statInfo struct {
	pid      int
	pgrp     int
	ticks    uint64
	rssPages int64
}

// parseStat reads the fields we need out of /proc/<pid>/stat. The comm field is
// wrapped in parentheses and may itself contain spaces or parentheses, so the
// split starts after the last ')'.
func parseStat(raw []byte) (statInfo, error) {
	text := string(raw)
	end := strings.LastIndex(text, ")")
	if end < 0 || end+2 >= len(text) {
		return statInfo{}, fmt.Errorf("metrics: malformed stat")
	}
	head := text[:end]
	open := strings.Index(head, "(")
	if open < 0 {
		return statInfo{}, fmt.Errorf("metrics: malformed stat")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(head[:open]))
	if err != nil {
		return statInfo{}, err
	}
	fields := strings.Fields(text[end+2:])
	// fields[0] is state (field 3). utime/stime are fields 14/15, pgrp is 5,
	// rss is 24.
	if len(fields) < 24 {
		return statInfo{}, fmt.Errorf("metrics: short stat")
	}
	pgrp, _ := strconv.Atoi(fields[2])
	utime, _ := strconv.ParseUint(fields[11], 10, 64)
	stime, _ := strconv.ParseUint(fields[12], 10, 64)
	rssPages, _ := strconv.ParseInt(fields[21], 10, 64)
	return statInfo{pid: pid, pgrp: pgrp, ticks: utime + stime, rssPages: rssPages}, nil
}

// residentBytes prefers VmRSS from status; it falls back to the stat rss field,
// which is in pages.
func residentBytes(pid int, pages int64) uint64 {
	if raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
						return kb * 1024
					}
				}
			}
		}
	}
	if pages > 0 {
		return uint64(pages) * uint64(os.Getpagesize())
	}
	return 0
}

func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}
