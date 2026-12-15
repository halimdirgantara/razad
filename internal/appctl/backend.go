package appctl

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// UserManager creates or resolves the fixed system user for an app.
type UserManager interface {
	Ensure(appID string) (uid, gid int, err error)
	Remove(appID string) error
}

// Backend performs fixed-root filesystem work. Chown is injectable so unit
// tests can run without root; production uses Lchown.
type Backend struct {
	Paths     Paths
	Users     UserManager
	NginxDir  string
	RazadGID  int
	DaemonUID int
	DBUID     int
	DBGID     int
	Chown     func(path string, uid, gid int) error
	Now       func() time.Time
	exec      ExecFunc
}

// NewBackend creates a backend rooted at root.
func NewBackend(root string, users UserManager) (*Backend, error) {
	p, err := NewPaths(root)
	if err != nil {
		return nil, err
	}
	return &Backend{Paths: p, Users: users, Chown: os.Lchown, Now: time.Now}, nil
}

// Prepare creates the fixed directory tree and one system user. It never
// accepts a path and refuses symlink leaves.
func (b *Backend) Prepare(appID string) error {
	if !appIDPattern.MatchString(appID) {
		return fmt.Errorf("appctl: invalid app id")
	}
	uid, gid, err := b.Users.Ensure(appID)
	if err != nil {
		return err
	}
	for _, dir := range []string{
		filepath.Join(b.Paths.rootDir(), "inbox"),
		filepath.Join(b.Paths.rootDir(), "apps"),
		filepath.Join(b.Paths.rootDir(), "appdata"),
		filepath.Join(b.Paths.rootDir(), "appenv"),
		filepath.Join(b.Paths.rootDir(), "logs"),
		filepath.Join(b.Paths.rootDir(), "snapshots"),
		filepath.Join(b.Paths.rootDir(), "tmp"),
	} {
		if err := b.ensureDir(dir, 0o755, 0, 0); err != nil {
			return err
		}
	}
	// The daemon reads app logs through the razad group; the parent must be
	// traversable by it even though the leaf stays root-owned.
	if err := b.ensureDir(filepath.Join(b.Paths.rootDir(), "logs"), 0o750, 0, b.RazadGID); err != nil {
		return err
	}
	// apps/ is written by the daemon (upload temp dirs) and traversed by app
	// UIDs; it must not be root-only.
	if err := b.ensureDir(filepath.Join(b.Paths.rootDir(), "apps"), 0o711, b.DaemonUID, b.RazadGID); err != nil {
		return err
	}
	// Clean a source-swap leftover from older daemons; it can contain
	// root-owned releases and only the helper can remove it.
	_ = os.RemoveAll(filepath.Join(b.Paths.appDir(appID), ".upload-old"))
	for _, item := range []struct {
		path string
		mode os.FileMode
	}{
		{b.Paths.appDir(appID), 0o711},
		{b.Paths.source(appID), 0o500},
		{b.Paths.releases(appID), 0o711},
		{b.Paths.shared(appID), 0o700},
		{b.Paths.tmpDir(appID), 0o700},
		{b.Paths.logDir(appID), 0o750},
		{b.Paths.inbox(appID), 0o700},
	} {
		itemUID, itemGID := uid, gid
		if item.path == b.Paths.appDir(appID) {
			itemUID, itemGID = b.DaemonUID, b.RazadGID
		}
		if item.path == b.Paths.releases(appID) {
			itemUID, itemGID = 0, 0
		}
		if item.path == b.Paths.inbox(appID) {
			itemUID, itemGID = b.DaemonUID, b.RazadGID
		}
		if err := b.ensureDir(item.path, item.mode, itemUID, itemGID); err != nil {
			return err
		}
	}
	if err := b.ensureParent(filepath.Dir(b.Paths.appData(appID)), 0o755, 0, 0); err != nil {
		return err
	}
	if err := b.ensureParent(filepath.Dir(b.Paths.envFile(appID)), 0o755, 0, 0); err != nil {
		return err
	}
	return nil
}

func (b *Backend) ensureParent(path string, mode os.FileMode, uid, gid int) error {
	if err := os.MkdirAll(path, mode); err != nil {
		return err
	}
	// The data root and its parents belong to the daemon; changing their
	// owner makes the SQLite database read-only. Only the leaf is chowned.
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: %s must be a real directory", path)
	}
	return nil
}

func (b *Backend) ensureDir(path string, mode os.FileMode, uid, gid int) error {
	if err := b.ensureParent(filepath.Dir(path), 0o755, 0, 0); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("appctl: %s is not a real directory", path)
		}
	} else if os.IsNotExist(err) {
		if err := os.Mkdir(path, mode); err != nil {
			return err
		}
	} else {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	if err := b.safeLeaf(path, b.Chown, uid, gid); err != nil {
		return err
	}
	return nil
}

func (b *Backend) safeLeaf(path string, fn func(string, int, int) error, uid, gid int) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: refusing symlink %s", path)
	}
	if err := fn(path, uid, gid); err != nil {
		return err
	}
	return nil
}

// ReplaceSource promotes inbox/<appID>/source into the app tree, keeping the
// previous source as source.prev. The inbox leaf must already exist and pass a
// symlink scan.
func (b *Backend) ReplaceSource(appID string) error {
	if !appIDPattern.MatchString(appID) {
		return fmt.Errorf("appctl: invalid app id")
	}
	inbox := b.Paths.inboxSource(appID)
	if err := b.validateTree(inbox); err != nil {
		return err
	}
	uid, gid, err := b.Users.Ensure(appID)
	if err != nil {
		return err
	}
	src := b.Paths.source(appID)
	prev := b.Paths.previousSource(appID)
	_ = os.RemoveAll(prev)
	if _, err := os.Lstat(src); err == nil {
		if err := os.Rename(src, prev); err != nil {
			return err
		}
	}
	if err := os.Rename(inbox, src); err != nil {
		return err
	}
	return b.chownTree(src, uid, gid)
}

// CreateRelease copies source into releases/<id>. Source remains untouched.
func (b *Backend) CreateRelease(appID, deploymentID string) error {
	if !deploymentIDPattern.MatchString(deploymentID) {
		return fmt.Errorf("appctl: invalid deployment id")
	}
	uid, gid, err := b.Users.Ensure(appID)
	if err != nil {
		return err
	}
	src := b.Paths.source(appID)
	if err := b.validateTree(src); err != nil {
		return err
	}
	dst := b.Paths.release(appID, deploymentID)
	_ = os.RemoveAll(dst)
	if err := copyTree(src, dst); err != nil {
		return err
	}
	return b.chownTree(dst, uid, gid)
}

func copyTree(src, dst string) error {
	return copyTreeSkip(src, dst, nil)
}

func copyTreeSkip(src, dst string, skipTop map[string]bool) error {
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if skipTop != nil {
			top := strings.Split(rel, string(filepath.Separator))[0]
			if skipTop[top] {
				if entry.IsDir() && path != src {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("appctl: refusing symlink %s", path)
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("appctl: refusing special file %s", path)
		}
		in, err := openRegularNoFollow(path)
		if err != nil {
			return err
		}
		defer in.Close()
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0o600
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func (b *Backend) chownTree(root string, uid, gid int) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("appctl: symlink in tree %s", path)
		}
		return b.Chown(path, uid, gid)
	})
}

func (b *Backend) validateTree(root string) error {
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("appctl: %s must be a directory", root)
	}
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("appctl: symlink %s", path)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("appctl: special file %s", path)
		}
		return nil
	})
}

// SnapshotData copies the app SQLite file (and WAL siblings) into snapshots.
func (b *Backend) SnapshotData(appID string) (string, error) {
	src := b.Paths.appData(appID)
	info, err := os.Lstat(src)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("appctl: appdata is not a regular file")
	}
	dstDir := b.Paths.snapshotDir(appID)
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return "", err
	}
	stamp := b.Now().UTC().Format("20060102T150405Z")
	dst := filepath.Join(dstDir, stamp+".sqlite")
	in, err := openRegularNoFollow(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return dst, nil
}

// Remove deletes every derived path for an app. Caller must stop it first.
func (b *Backend) Remove(appID string) error {
	if !appIDPattern.MatchString(appID) {
		return fmt.Errorf("appctl: invalid app id")
	}
	for _, path := range []string{
		b.Paths.appDir(appID),
		b.Paths.appData(appID),
		b.Paths.appData(appID) + "-wal",
		b.Paths.appData(appID) + "-shm",
		b.Paths.logDir(appID),
		b.Paths.envFile(appID),
		b.Paths.tmpDir(appID),
		b.Paths.snapshotDir(appID),
		b.Paths.inbox(appID),
	} {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	b.removeNetworkIsolation(context.Background(), appID)
	return b.Users.Remove(appID)
}

// Dispatch handles one validated request. Process start/stop is intentionally
// not implemented in this backend slice; it returns a stable error so callers
// cannot mistake the helper for a working supervisor.
func (b *Backend) Dispatch(req Request) Response {
	var err error
	switch req.Method {
	case MethodPrepare:
		err = b.Prepare(req.AppID)
	case MethodReplaceSource:
		err = b.ReplaceSource(req.AppID)
	case MethodCreateRelease:
		err = b.CreateRelease(req.AppID, req.DeploymentID)
	case MethodSnapshotData:
		path, e := b.SnapshotData(req.AppID)
		if e != nil {
			err = e
		} else {
			return Response{Output: path}
		}
	case MethodRemove:
		err = b.Remove(req.AppID)
	case MethodStart:
		err = b.Start(context.Background(), req.AppID, req.DeploymentID, req.Command, req.Env)
	case MethodStartCurrent:
		err = b.StartCurrent(context.Background(), req.AppID, req.Command, req.Env)
	case MethodStartLegacy:
		err = b.StartLegacy(context.Background(), req.AppID, req.Command, req.Env)
	case MethodStartDeployment:
		err = b.StartDeployment(context.Background(), req.AppID, req.DeploymentID, req.Command, req.Env)
	case MethodStop:
		err = b.Stop(context.Background(), req.AppID)
	case MethodRestart:
		err = b.Restart(context.Background(), req.AppID)
	case MethodStatus:
		state, e := b.Status(context.Background(), req.AppID)
		if e != nil {
			err = e
		} else {
			return Response{State: state}
		}
	case MethodPID:
		pid, e := b.PID(context.Background(), req.AppID)
		if e != nil {
			err = e
		} else {
			return Response{PID: pid}
		}
	case MethodRunBuild:
		out, exit, e := b.RunBuild(context.Background(), req.AppID, req.DeploymentID, req.Command, req.Env, time.Duration(req.TimeoutMS)*time.Millisecond)
		if e != nil {
			err = e
		} else {
			return Response{Output: out, ExitCode: exit}
		}
	case MethodRunBuildLegacy:
		out, exit, e := b.RunBuildLegacy(context.Background(), req.AppID, req.Command, req.Env, time.Duration(req.TimeoutMS)*time.Millisecond)
		if e != nil {
			err = e
		} else {
			return Response{Output: out, ExitCode: exit}
		}
	case MethodPromote:
		err = b.Promote(req.AppID, req.DeploymentID)
	case MethodProxyApply:
		err = b.ApplyProxy(req.Stem, req.Config)
	case MethodProxyRollback:
		err = b.RollbackProxy(req.Stem)
	case MethodStartService:
		err = b.StartService(context.Background(), req.AppID, req.Command, req.Env, req.Port, req.Engine)
	case MethodStopService:
		err = b.StopService(context.Background(), req.AppID, req.Port)
	case MethodStatusService:
		state, e := b.StatusService(context.Background(), req.AppID)
		if e != nil {
			err = e
		} else {
			return Response{State: state}
		}
	case MethodInstallPackage:
		var output string
		output, err = b.InstallPackage(context.Background(), req.PackageID)
		if err == nil {
			return Response{Output: output}
		}
	case MethodRemoveService:
		err = b.RemoveService(context.Background(), req.AppID, req.Port)
	case MethodPIDService:
		pid, e := b.PIDService(context.Background(), req.AppID)
		if e != nil {
			err = e
		} else {
			return Response{PID: pid}
		}
	case MethodMigrate, MethodPing:
		err = fmt.Errorf("not implemented in this slice")
	}
	if err != nil {
		return Response{Error: strings.TrimPrefix(err.Error(), "appctl: ")}
	}
	return Response{State: "ok"}
}

// copyTreeOutput copies build artifacts back into a daemon-owned workdir. It
// accepts relative symlinks (npm .bin is full of them) but refuses absolute
// links and links that escape the destination.
func openRegularNoFollow(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("appctl: %s is not a regular file", path)
	}
	return f, nil
}

func copyTreeOutput(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if filepath.IsAbs(link) {
				return fmt.Errorf("appctl: absolute symlink %s", path)
			}
			clean := filepath.Clean(filepath.Join(filepath.Dir(rel), link))
			if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
				return fmt.Errorf("appctl: escaping symlink %s", path)
			}
			return os.Symlink(link, target)
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("appctl: refusing special file %s", path)
		}
		in, err := openRegularNoFollow(path)
		if err != nil {
			return err
		}
		defer in.Close()
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0o600
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func (b *Backend) chownTreeAllowSymlinks(root string, uid, gid int) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return b.Chown(path, uid, gid)
	})
}
