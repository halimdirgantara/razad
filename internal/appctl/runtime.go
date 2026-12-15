package appctl

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ExecFunc runs one command. The root helper uses it for systemctl,
// systemd-run, and app builds; tests inject a recorder.
type ExecFunc func(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error)

// SetExec replaces the command executor (tests only).
func (b *Backend) SetExec(fn ExecFunc) { b.exec = fn }

func defaultExec(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = env
	if cred != nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred, Setpgid: true}
	}
	out, err := cmd.CombinedOutput()
	if cred != nil && cmd.Process != nil {
		// A build can daemonize a child and leave it holding the workdir; kill
		// the whole process group before the caller copies artifacts back.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return string(out), err
}

func (b *Backend) run(ctx context.Context, dir string, cred *syscall.Credential, env []string, name string, args ...string) (string, error) {
	if b.exec == nil {
		return defaultExec(ctx, dir, cred, env, name, args...)
	}
	return b.exec(ctx, dir, cred, env, name, args...)
}

func (b *Backend) unitName(appID string) string { return "razad-app-" + appID[:16] }

// Promote atomically points current at a release. The symlink is owned by
// root; app code cannot replace it.
func (b *Backend) Promote(appID, deploymentID string) error {
	if !appIDPattern.MatchString(appID) || !deploymentIDPattern.MatchString(deploymentID) {
		return fmt.Errorf("appctl: invalid id")
	}
	release := b.Paths.release(appID, deploymentID)
	info, err := os.Lstat(release)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: release does not exist")
	}
	current := b.Paths.current(appID)
	tmp := current + ".new"
	_ = os.Remove(tmp)
	if err := os.Symlink(filepath.Join("releases", deploymentID), tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, current); err != nil {
		return err
	}
	return nil
}

// Start launches the app from current through a transient systemd unit.
func (b *Backend) Start(ctx context.Context, appID, deploymentID, command string, env map[string]string) error {
	if b.exec == nil {
		b.exec = defaultExec
	}
	// The data root is 0700 for the daemon; app users must be able to traverse
	// it to reach their own 0700 release, but not list or read sibling paths.
	_ = os.Chmod(b.Paths.rootDir(), 0o711)
	if !appIDPattern.MatchString(appID) || !deploymentIDPattern.MatchString(deploymentID) {
		return fmt.Errorf("appctl: invalid id")
	}
	uid, gid, err := b.Users.Ensure(appID)
	if err != nil {
		return err
	}
	if err := b.ensureDir(b.Paths.tmpDir(appID), 0o700, uid, gid); err != nil {
		return err
	}
	if err := b.ensureDir(b.Paths.appDir(appID), 0o711, b.DaemonUID, b.RazadGID); err != nil {
		return err
	}
	if err := b.ensureDir(filepath.Join(b.Paths.rootDir(), "logs"), 0o750, 0, b.RazadGID); err != nil {
		return err
	}
	if err := b.ensureDir(b.Paths.logDir(appID), 0o750, 0, b.RazadGID); err != nil {
		return err
	}
	// appenv is shared by every app and is read by systemd as root. Keep it
	// root-owned: an app must never be able to plant a symlink named
	// <other-app>.env.
	envDir := filepath.Dir(b.Paths.envFile(appID))
	if err := b.ensureDir(envDir, 0o700, 0, 0); err != nil {
		return err
	}
	release := b.Paths.release(appID, deploymentID)
	if info, err := os.Lstat(release); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: release does not exist")
	}
	if err := b.Promote(appID, deploymentID); err != nil {
		return err
	}
	envFile := b.Paths.envFile(appID)
	if err := writeEnvFile(envFile, env); err != nil {
		return err
	}
	logFile := b.Paths.logFile(appID)
	if info, err := os.Lstat(logFile); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("appctl: log file is not a regular file")
		}
	} else if os.IsNotExist(err) {
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o640)
		if err != nil {
			return err
		}
		_ = f.Close()
	} else {
		return err
	}
	if err := os.Chmod(logFile, 0o640); err != nil {
		return err
	}
	if err := b.Chown(logFile, 0, b.RazadGID); err != nil {
		return err
	}
	if err := b.ensureNetworkIsolation(ctx, uid); err != nil {
		return err
	}
	_, _ = b.run(ctx, "", nil, nil, "systemctl", "stop", b.unitName(appID))
	_, _ = b.run(ctx, "", nil, nil, "systemctl", "reset-failed", b.unitName(appID))

	args := []string{
		"--unit=" + b.unitName(appID),
		"--collect",
		"--uid=" + strconv.Itoa(uid),
		"--gid=" + strconv.Itoa(gid),
		"--working-directory=" + b.Paths.current(appID),
		"--property=CPUAccounting=yes",
		"--property=CPUQuota=200%",
		"--property=MemoryAccounting=yes",
		"--property=MemoryMax=1G",
		"--property=TasksAccounting=yes",
		"--property=TasksMax=512",
		"--property=NoNewPrivileges=yes",
		"--property=PrivateTmp=yes",
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=yes",
		"--property=RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX",
		"--property=EnvironmentFile=" + envFile,
		"--property=StandardOutput=append:" + logFile,
		"--property=StandardError=append:" + logFile,
		"--property=ReadWritePaths=" + strings.Join(func() []string {
			paths := []string{b.Paths.appDir(appID), b.Paths.tmpDir(appID)}
			if _, err := os.Stat(b.Paths.appData(appID)); err == nil {
				paths = append(paths, b.Paths.appData(appID))
			}
			return paths
		}(), " "),
		"/bin/sh", "-lc", command,
	}
	if _, err := b.run(ctx, "", nil, nil, "systemd-run", args...); err != nil {
		return err
	}
	return nil
}

// ensureNetworkIsolation drops outbound traffic from the app UID to the daemon
// port and the app port range. It does not block the app's own listen socket;
// nftables output hooks see connections made by the app, not its bind.
func (b *Backend) ensureNetworkIsolation(ctx context.Context, uid int) error {
	if _, err := b.run(ctx, "", nil, nil, "nft", "list", "table", "inet", "razad"); err != nil {
		if _, err := b.run(ctx, "", nil, nil, "nft", "add", "table", "inet", "razad"); err != nil {
			return fmt.Errorf("appctl: nft table: %w", err)
		}
		if _, err := b.run(ctx, "", nil, nil, "nft", "add", "chain", "inet", "razad", "output",
			"{", "type", "filter", "hook", "output", "priority", "0", ";", "policy", "accept", ";", "}"); err != nil {
			return fmt.Errorf("appctl: nft chain: %w", err)
		}
	}
	out, err := b.run(ctx, "", nil, nil, "nft", "list", "chain", "inet", "razad", "output")
	if err != nil {
		return fmt.Errorf("appctl: nft list: %w", err)
	}
	if err := b.ensureDBPortSet(ctx); err != nil {
		return err
	}
	for _, rule := range []struct {
		dport  string
		marker string
	}{
		{"8080", fmt.Sprintf("skuid %d tcp dport 8080", uid)},
		{"8000-8999", fmt.Sprintf("skuid %d tcp dport 8000-8999", uid)},
		{"@db_ports", fmt.Sprintf("skuid %d tcp dport @db_ports", uid)},
	} {
		if strings.Contains(out, rule.marker) {
			continue
		}
		if _, err := b.run(ctx, "", nil, nil, "nft", "add", "rule", "inet", "razad", "output",
			"meta", "skuid", strconv.Itoa(uid), "tcp", "dport", rule.dport, "drop"); err != nil {
			return fmt.Errorf("appctl: nft rule: %w", err)
		}
	}
	return nil
}

func (b *Backend) ensureDBPortSet(ctx context.Context) error {
	if _, err := b.run(ctx, "", nil, nil, "nft", "list", "set", "inet", "razad", "db_ports"); err == nil {
		return nil
	}
	_, err := b.run(ctx, "", nil, nil, "nft", "add", "set", "inet", "razad", "db_ports",
		"{", "type", "inet_service", ";", "}")
	if err != nil {
		return fmt.Errorf("appctl: database port set: %w", err)
	}
	return nil
}

func (b *Backend) removeNetworkIsolation(ctx context.Context, appID string) {
	uid, _, err := b.Users.Ensure(appID)
	if err != nil {
		return
	}
	out, err := b.run(ctx, "", nil, nil, "nft", "-a", "list", "chain", "inet", "razad", "output")
	if err != nil {
		return
	}
	marker := fmt.Sprintf("skuid %d", uid)
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, marker) && strings.Contains(line, "handle") {
			idx := strings.LastIndex(line, "handle ")
			if idx >= 0 {
				handle := strings.TrimSpace(line[idx+len("handle "):])
				_, _ = b.run(ctx, "", nil, nil, "nft", "delete", "rule", "inet", "razad", "output", "handle", handle)
			}
		}
	}
}

func writeEnvFile(path string, env map[string]string) error {
	keys := make([]string, 0, len(env))
	for key := range env {
		if strings.HasPrefix(key, "RAZAD_") || strings.ContainsAny(key, " =\n\t") {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, key := range keys {
		value := strings.ReplaceAll(env[key], "'", "'\\''")
		fmt.Fprintf(&b, "%s='%s'\n", key, value)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// StartLegacy imports the daemon's existing apps/<id> workdir into a release,
// then starts that release. It is a migration bridge: the daemon keeps its
// existing build pipeline, but app runtime files become app-owned and the
// running process gets its own UID. The synthetic release id is derived from
// the app id, not supplied by the caller.
func (b *Backend) StartLegacy(ctx context.Context, appID, command string, env map[string]string) error {
	legacy := b.Paths.appDir(appID)
	sourceDir := b.Paths.source(appID)
	if nonEmptyDir(sourceDir) {
		legacy = sourceDir
	}
	if info, err := os.Lstat(legacy); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		id := legacyReleaseID(appID)
		dst := b.Paths.release(appID, id)
		_ = os.RemoveAll(dst)
		if err := copyTreeSkip(legacy, dst, map[string]bool{"releases": true, "shared": true, "current": true, "source": true}); err != nil {
			return err
		}
		uid, gid, err := b.Users.Ensure(appID)
		if err != nil {
			return err
		}
		if err := b.ensureDir(b.Paths.releases(appID), 0o711, 0, 0); err != nil {
			return err
		}
		if err := b.chownTree(dst, uid, gid); err != nil {
			return err
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			db := b.Paths.appData(appID) + suffix
			if _, err := os.Lstat(db); err == nil {
				if err := b.Chown(db, uid, gid); err != nil {
					return err
				}
			}
		}
		if err := b.Promote(appID, id); err != nil {
			return err
		}
	}
	return b.StartCurrent(ctx, appID, command, env)
}

// StartDeployment imports the daemon's built staging directory for a specific
// deployment into an app-owned release, then starts it. The daemon never
// promotes source into the app tree itself.
func (b *Backend) StartDeployment(ctx context.Context, appID, deploymentID, command string, env map[string]string) error {
	if !deploymentIDPattern.MatchString(deploymentID) {
		return fmt.Errorf("appctl: invalid deployment id")
	}
	src := b.Paths.appDir(appID) + ".stage-" + deploymentID
	if info, err := os.Lstat(src); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		inboxStage := b.Paths.inboxRelease(appID, deploymentID)
		if inboxInfo, inboxErr := os.Lstat(inboxStage); inboxErr == nil && inboxInfo.IsDir() && inboxInfo.Mode()&os.ModeSymlink == 0 {
			src = inboxStage
		} else {
			return fmt.Errorf("appctl: staging directory missing")
		}
	}
	dst := b.Paths.release(appID, deploymentID)
	_ = os.RemoveAll(dst)
	if err := copyTreeOutput(src, dst); err != nil {
		return err
	}
	uid, gid, err := b.Users.Ensure(appID)
	if err != nil {
		return err
	}
	if err := b.ensureDir(b.Paths.releases(appID), 0o711, 0, 0); err != nil {
		return err
	}
	if err := b.chownTreeAllowSymlinks(dst, uid, gid); err != nil {
		return err
	}
	if err := b.Promote(appID, deploymentID); err != nil {
		return err
	}
	return b.StartCurrent(ctx, appID, command, env)
}

func nonEmptyDir(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) > 0
}

func legacyReleaseID(appID string) string {
	sum := sha256.Sum256([]byte("legacy:" + appID))
	return hex.EncodeToString(sum[:16])
}

// StartCurrent starts the release currently pointed to by current.
func (b *Backend) StartCurrent(ctx context.Context, appID, command string, env map[string]string) error {
	target, err := os.Readlink(b.Paths.current(appID))
	if err != nil {
		return fmt.Errorf("appctl: no current release")
	}
	deploymentID := filepath.Base(target)
	if !deploymentIDPattern.MatchString(deploymentID) {
		return fmt.Errorf("appctl: invalid current release")
	}
	if info, err := os.Lstat(b.Paths.release(appID, deploymentID)); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: no current release")
	}
	return b.Start(ctx, appID, deploymentID, command, env)
}

// Stop stops the app unit.
func (b *Backend) Stop(ctx context.Context, appID string) error {
	if !appIDPattern.MatchString(appID) {
		return fmt.Errorf("appctl: invalid app id")
	}
	_, err := b.run(ctx, "", nil, nil, "systemctl", "stop", b.unitName(appID))
	return err
}

// Restart restarts the app unit.
func (b *Backend) Restart(ctx context.Context, appID string) error {
	if !appIDPattern.MatchString(appID) {
		return fmt.Errorf("appctl: invalid app id")
	}
	_, err := b.run(ctx, "", nil, nil, "systemctl", "restart", b.unitName(appID))
	return err
}

// Status returns systemd's active state.
func (b *Backend) Status(ctx context.Context, appID string) (string, error) {
	if !appIDPattern.MatchString(appID) {
		return "", fmt.Errorf("appctl: invalid app id")
	}
	out, err := b.run(ctx, "", nil, nil, "systemctl", "is-active", b.unitName(appID))
	state := strings.TrimSpace(out)
	if state == "" && err != nil {
		return "unknown", err
	}
	return state, nil
}

// PID returns systemd's MainPID.
func (b *Backend) PID(ctx context.Context, appID string) (int, error) {
	out, err := b.run(ctx, "", nil, nil, "systemctl", "show", "-p", "MainPID", "--value", b.unitName(appID))
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// RunBuild executes a build command as the app user inside a release. It does
// not use systemd-run; the helper is root and drops credentials for this child.
func (b *Backend) RunBuild(ctx context.Context, appID, deploymentID, command string, env map[string]string, timeout time.Duration) (string, int, error) {
	uid, gid, err := b.Users.Ensure(appID)
	if err != nil {
		return "", -1, err
	}
	release := b.Paths.release(appID, deploymentID)
	if info, err := os.Lstat(release); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", -1, fmt.Errorf("appctl: release does not exist")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var envList []string
	for key, value := range env {
		if strings.HasPrefix(key, "RAZAD_") {
			continue
		}
		envList = append(envList, key+"="+value)
	}
	envList = append(envList, "HOME="+release, "PWD="+release)
	cred := &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	out, runErr := b.runBuildShell(ctx, release, cred, envList, command, timeout)
	exit := 0
	if runErr != nil {
		exit = 1
		if ctx.Err() == context.DeadlineExceeded {
			return out, -1, fmt.Errorf("appctl: build timed out")
		}
	}
	return out, exit, nil
}

// RunBuildLegacy runs a build command in an app-owned copy of apps/<id>,
// then copies the result back to the daemon-owned workdir. The daemon keeps
// its pipeline and can read the artifacts, but build code never runs under the
// daemon UID and cannot read razad.db/secret.key.
func (b *Backend) RunBuildLegacy(ctx context.Context, appID, command string, env map[string]string, timeout time.Duration) (string, int, error) {
	legacy := b.Paths.appDir(appID)
	// A Git deploy builds in apps/<id>.stage-<deploymentID>; uploaded apps
	// build from the helper-imported source/ tree when present.
	buildDir := legacy
	if stages, _ := filepath.Glob(legacy + ".stage-*"); len(stages) == 1 {
		buildDir = stages[0]
	} else if inboxStages, _ := filepath.Glob(filepath.Join(b.Paths.inbox(appID), "release", "*")); len(inboxStages) == 1 {
		buildDir = inboxStages[0]
	} else if nonEmptyDir(b.Paths.source(appID)) {
		buildDir = b.Paths.source(appID)
	}
	info, err := os.Lstat(buildDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", -1, fmt.Errorf("appctl: legacy workdir does not exist")
	}
	uid, gid, err := b.Users.Ensure(appID)
	if err != nil {
		return "", -1, err
	}
	orig, err := os.Stat(buildDir)
	if err != nil {
		return "", -1, err
	}
	origUID := int(orig.Sys().(*syscall.Stat_t).Uid)
	origGID := int(orig.Sys().(*syscall.Stat_t).Gid)
	sandbox, err := os.MkdirTemp(filepath.Join(b.Paths.rootDir(), "tmp"), "build-"+appID+"-")
	if err != nil {
		return "", -1, err
	}
	defer os.RemoveAll(sandbox)
	// The app UID needs traverse permission to its own src, but must not list
	// sibling build directories.
	if err := os.Chmod(sandbox, 0o711); err != nil {
		return "", -1, err
	}
	work := filepath.Join(sandbox, "src")
	if err := copyTreeSkip(buildDir, work, map[string]bool{"releases": true, "shared": true, "current": true}); err != nil {
		return "", -1, err
	}
	if err := b.chownTree(work, uid, gid); err != nil {
		return "", -1, err
	}
	// The source tree may be 0500; the build user must be able to chdir into
	// its sandbox root (systemd-run resolves WorkingDirectory after --uid).
	if err := os.Chmod(work, 0o700); err != nil {
		return "", -1, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	envList := appEnvList(work, env)
	cred := &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	out, runErr := b.runBuildShell(ctx, work, cred, envList, command, timeout)
	if ctx.Err() == context.DeadlineExceeded {
		return out, -1, fmt.Errorf("appctl: build timed out")
	}
	if runErr == nil {
		if err := copyTreeOutput(work, buildDir); err != nil {
			return out, -1, err
		}
		if err := b.chownTreeAllowSymlinks(buildDir, origUID, origGID); err != nil {
			return out, -1, err
		}
	}
	exit := 0
	if runErr != nil {
		exit = 1
	}
	return out, exit, nil
}

// runBuildShell bounds a build process tree with RLIMIT_AS/NPROC/CPU. A
// fake executor (tests) is called directly so command assertions stay simple.
func (b *Backend) runBuildShell(ctx context.Context, dir string, cred *syscall.Credential, env []string, command string, timeout time.Duration) (string, error) {
	if b.exec != nil {
		return b.run(ctx, dir, cred, env, "/bin/sh", "-lc", command)
	}
	if _, err := os.Stat("/usr/bin/systemd-run"); err == nil {
		return b.runBuildUnit(ctx, dir, cred, env, command, timeout)
	}
	cpu := int(timeout.Seconds()) + 1
	if cpu < 1 || cpu > 300 {
		cpu = 300
	}
	return b.run(ctx, dir, cred, env, "/usr/bin/prlimit",
		"--as=2147483648", "--nproc=512", fmt.Sprintf("--cpu=%d", cpu), "--",
		"/bin/sh", "-lc", command)
}

// runBuildUnit runs the build in a transient unit with KillMode=control-group.
// The build may spawn setsid children; systemctl stop after the main process
// exits kills the whole cgroup before artifacts are copied back.
func (b *Backend) runBuildUnit(ctx context.Context, dir string, cred *syscall.Credential, env []string, command string, timeout time.Duration) (string, error) {
	var random [6]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	unit := "razad-build-" + hex.EncodeToString(random[:])
	runtimeSec := int(timeout.Seconds())
	if runtimeSec < 1 {
		runtimeSec = 1
	}
	args := []string{
		"--unit=" + unit,
		"--wait",
		"--pipe",
		"--collect",
		"--property=KillMode=control-group",
		"--property=TimeoutStopSec=10",
		"--property=MemoryMax=2G",
		"--property=TasksMax=512",
		"--property=CPUQuota=200%",
		fmt.Sprintf("--property=RuntimeMaxSec=%d", runtimeSec),
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=true",
		"--property=PrivateTmp=true",
		"--property=ReadWritePaths=" + dir,
		"--working-directory=" + dir,
	}
	if cred != nil {
		args = append(args, fmt.Sprintf("--uid=%d", cred.Uid), fmt.Sprintf("--gid=%d", cred.Gid))
	}
	for _, item := range env {
		args = append(args, "--setenv="+item)
	}
	args = append(args, "--", "/bin/sh", "-lc", command)
	out, runErr := b.run(ctx, "", nil, nil, "/usr/bin/systemd-run", args...)

	// Even if the client timed out, make sure the unit's whole cgroup is gone.
	cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, _ = b.run(cleanup, "", nil, nil, "systemctl", "kill", "--kill-whom=all", unit)
	_, _ = b.run(cleanup, "", nil, nil, "systemctl", "stop", unit)
	_, _ = b.run(cleanup, "", nil, nil, "systemctl", "reset-failed", unit)
	return out, runErr
}

func appEnvList(work string, env map[string]string) []string {
	var envList []string
	for key, value := range env {
		if strings.HasPrefix(key, "RAZAD_") || strings.ContainsAny(key, " =\n\t") {
			continue
		}
		envList = append(envList, key+"="+value)
	}
	return append(envList, "HOME="+work, "PWD="+work)
}
