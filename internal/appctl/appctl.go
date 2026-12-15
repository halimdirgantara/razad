// Package appctl defines the fixed-root protocol between the Razad daemon and
// the root-owned app supervisor. The daemon may only send IDs and commands;
// every filesystem path is derived from Config.Root by the helper.
package appctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"
)

// Method names are intentionally closed. The helper never executes a shell
// method selected by the caller beyond these values.
type Method string

const (
	MethodPrepare         Method = "prepare"
	MethodReplaceSource   Method = "replace_source"
	MethodCreateRelease   Method = "create_release"
	MethodRunBuild        Method = "run_build"
	MethodRunBuildLegacy  Method = "run_build_legacy"
	MethodStart           Method = "start"
	MethodStartCurrent    Method = "start_current"
	MethodStartLegacy     Method = "start_legacy"
	MethodStartDeployment Method = "start_deployment"
	MethodStop            Method = "stop"
	MethodRestart         Method = "restart"
	MethodStatus          Method = "status"
	MethodPID             Method = "pid"
	MethodPromote         Method = "promote"
	MethodSnapshotData    Method = "snapshot_data"
	MethodRemove          Method = "remove"
	MethodMigrate         Method = "migrate"
	MethodProxyApply      Method = "proxy_apply"
	MethodProxyRollback   Method = "proxy_rollback"
	MethodStartService    Method = "start_service"
	MethodStopService     Method = "stop_service"
	MethodStatusService   Method = "status_service"
	MethodPIDService      Method = "pid_service"
	MethodRemoveService   Method = "remove_service"
	MethodInstallPackage  Method = "install_package"
	MethodPing            Method = "ping"
)

var appIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var deploymentIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var stemPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}(--[a-z0-9][a-z0-9-]{0,62})?$`)

// Request is the complete wire surface. There is deliberately no path field.
type Request struct {
	Method       Method            `json:"method"`
	AppID        string            `json:"app_id"`
	DeploymentID string            `json:"deployment_id,omitempty"`
	Command      string            `json:"command,omitempty"`
	Stem         string            `json:"stem,omitempty"`
	Config       string            `json:"config,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	TimeoutMS    int               `json:"timeout_ms,omitempty"`
	Port         int               `json:"port,omitempty"`
	Engine       string            `json:"engine,omitempty"`
	PackageID    string            `json:"package_id,omitempty"`
}

// Response is the helper's answer. Error is a stable code, not a Go error
// string, so the daemon never logs helper internals.
type Response struct {
	Error    string `json:"error,omitempty"`
	State    string `json:"state,omitempty"`
	PID      int    `json:"pid,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
	Output   string `json:"output,omitempty"`
}

// Config is root-owned. Root and Socket are read from
// /etc/razad/appctl.conf; the daemon receives them read-only for validation.
type Config struct {
	Root      string
	Socket    string
	DaemonUID int
}

// Validate checks the root/socket configuration and rejects relative roots.
func (c Config) Validate() error {
	if !filepath.IsAbs(c.Root) || filepath.Clean(c.Root) != c.Root {
		return fmt.Errorf("appctl: root must be an absolute clean path")
	}
	if c.Socket == "" {
		return fmt.Errorf("appctl: socket is required")
	}
	if c.DaemonUID <= 0 {
		return fmt.Errorf("appctl: daemon uid is required")
	}
	return nil
}

// ValidateRequest rejects malformed IDs, unknown methods, and request payloads
// that look like filesystem paths. The last check is defense in depth; the wire
// type has no path field.
func ValidateRequest(r Request) error {
	switch r.Method {
	case MethodPrepare, MethodReplaceSource, MethodRemove, MethodMigrate, MethodSnapshotData:
		if r.DeploymentID != "" || r.Command != "" || len(r.Env) > 0 {
			return fmt.Errorf("appctl: unexpected payload for %s", r.Method)
		}
	case MethodCreateRelease, MethodPromote:
		if !deploymentIDPattern.MatchString(r.DeploymentID) {
			return fmt.Errorf("appctl: invalid deployment id")
		}
	case MethodRunBuild:
		if !deploymentIDPattern.MatchString(r.DeploymentID) {
			return fmt.Errorf("appctl: invalid deployment id")
		}
		if r.Command == "" || r.TimeoutMS <= 0 {
			return fmt.Errorf("appctl: build command and timeout are required")
		}
	case MethodRunBuildLegacy:
		if r.DeploymentID != "" || r.Command == "" || r.TimeoutMS <= 0 {
			return fmt.Errorf("appctl: build command and timeout are required")
		}
	case MethodStart:
		if !deploymentIDPattern.MatchString(r.DeploymentID) || r.Command == "" {
			return fmt.Errorf("appctl: deployment id and command are required")
		}
	case MethodStartCurrent:
		if r.Command == "" || r.DeploymentID != "" {
			return fmt.Errorf("appctl: command is required")
		}
	case MethodStartLegacy:
		if r.Command == "" || r.DeploymentID != "" {
			return fmt.Errorf("appctl: command is required")
		}
	case MethodStartDeployment:
		if !deploymentIDPattern.MatchString(r.DeploymentID) || r.Command == "" {
			return fmt.Errorf("appctl: deployment id and command are required")
		}
	case MethodStop, MethodRestart, MethodStatus, MethodPID:
		if r.DeploymentID != "" || r.Command != "" || len(r.Env) > 0 {
			return fmt.Errorf("appctl: unexpected payload for %s", r.Method)
		}
	case MethodStartService:
		if r.Command == "" || r.DeploymentID != "" || r.Port < 1 || r.Port > 65535 {
			return fmt.Errorf("appctl: service command and port are required")
		}
		switch r.Engine {
		case "postgresql", "mysql", "redis", "mongodb":
		default:
			return fmt.Errorf("appctl: invalid service engine")
		}
	case MethodInstallPackage:
		if r.PackageID == "" || len(r.PackageID) > 64 || r.AppID != "" || r.DeploymentID != "" || r.Command != "" || len(r.Env) > 0 {
			return fmt.Errorf("appctl: invalid package request")
		}
	case MethodRemoveService:
		if r.DeploymentID != "" || r.Command != "" || len(r.Env) > 0 {
			return fmt.Errorf("appctl: unexpected payload for %s", r.Method)
		}
	case MethodStopService, MethodStatusService, MethodPIDService:
		if r.DeploymentID != "" || r.Command != "" || len(r.Env) > 0 {
			return fmt.Errorf("appctl: unexpected payload for %s", r.Method)
		}
		if r.Method == MethodStopService && r.Port != 0 && (r.Port < 1 || r.Port > 65535) {
			return fmt.Errorf("appctl: invalid service port")
		}
	case MethodProxyApply:
		if !stemPattern.MatchString(r.Stem) || r.Config == "" || len(r.Config) > 128*1024 {
			return fmt.Errorf("appctl: invalid proxy config")
		}
	case MethodProxyRollback:
		if !stemPattern.MatchString(r.Stem) {
			return fmt.Errorf("appctl: invalid proxy stem")
		}
	case MethodPing:
	default:
		return fmt.Errorf("appctl: unknown method %q", r.Method)
	}
	if r.Method != MethodProxyApply && r.Method != MethodProxyRollback && r.Method != MethodInstallPackage && !appIDPattern.MatchString(r.AppID) {
		return fmt.Errorf("appctl: invalid app id")
	}
	for key, value := range r.Env {
		if key == "" || key == "RAZAD_SECRET_KEY" || key == "RAZAD_GIT_TOKEN" ||
			len(key) > 128 || len(value) > 16*1024 {
			return fmt.Errorf("appctl: rejected env entry")
		}
		if filepath.IsAbs(key) || filepath.IsAbs(value) {
			// Values are often paths; only keys are forbidden from being paths.
			if filepath.IsAbs(key) {
				return fmt.Errorf("appctl: path-like env key")
			}
		}
	}
	return nil
}

// Paths is the only place that turns an app ID into filesystem locations.
// Parent directories are root-owned; the daemon-owned inbox is the only place
// app code/build input is written by the daemon.
type Paths struct {
	root string
}

// NewPaths creates a path resolver for a validated root.
func NewPaths(root string) (Paths, error) {
	c := Config{Root: root, Socket: "unused", DaemonUID: 1}
	if err := c.Validate(); err != nil {
		return Paths{}, err
	}
	return Paths{root: root}, nil
}

func (p Paths) rootDir() string                 { return p.root }
func (p Paths) inbox(appID string) string       { return filepath.Join(p.root, "inbox", appID) }
func (p Paths) inboxSource(appID string) string { return filepath.Join(p.inbox(appID), "source") }
func (p Paths) inboxRelease(appID, deploymentID string) string {
	return filepath.Join(p.inbox(appID), "release", deploymentID)
}
func (p Paths) appDir(appID string) string { return filepath.Join(p.root, "apps", appID) }
func (p Paths) source(appID string) string { return filepath.Join(p.appDir(appID), "source") }
func (p Paths) previousSource(appID string) string {
	return filepath.Join(p.appDir(appID), "source.prev")
}
func (p Paths) releases(appID string) string { return filepath.Join(p.appDir(appID), "releases") }
func (p Paths) release(appID, deploymentID string) string {
	return filepath.Join(p.releases(appID), deploymentID)
}
func (p Paths) shared(appID string) string      { return filepath.Join(p.appDir(appID), "shared") }
func (p Paths) current(appID string) string     { return filepath.Join(p.appDir(appID), "current") }
func (p Paths) appData(appID string) string     { return filepath.Join(p.root, "appdata", appID+".sqlite") }
func (p Paths) logDir(appID string) string      { return filepath.Join(p.root, "logs", appID) }
func (p Paths) logFile(appID string) string     { return filepath.Join(p.logDir(appID), "output.log") }
func (p Paths) envFile(appID string) string     { return filepath.Join(p.root, "appenv", appID+".env") }
func (p Paths) tmpDir(appID string) string      { return filepath.Join(p.root, "tmp", appID) }
func (p Paths) snapshotDir(appID string) string { return filepath.Join(p.root, "snapshots", appID) }

// Client is the daemon-side socket client.
type Client struct {
	socket string
	dial   func(context.Context, string) (net.Conn, error)
}

// NewClient creates a client for a root-owned socket path.
func NewClient(socket string) *Client {
	return &Client{
		socket: socket,
		dial: func(ctx context.Context, path string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
	}
}

// SetDialer is test-only.
func (c *Client) SetDialer(dial func(context.Context, string) (net.Conn, error)) { c.dial = dial }

// Call sends one request and decodes one response.
// ApplyProxy asks the root helper to validate, promote, and reload an nginx site.
func (c *Client) ApplyProxy(ctx context.Context, stem, config string) error {
	_, err := c.Call(ctx, Request{Method: MethodProxyApply, Stem: stem, Config: config})
	return err
}

// InstallPackage asks the root helper to install one catalog package.
func (c *Client) InstallPackage(ctx context.Context, packageID string) (string, error) {
	resp, err := c.Call(ctx, Request{Method: MethodInstallPackage, PackageID: packageID})
	if err != nil {
		return "", err
	}
	return resp.Output, nil
}

// Prepare asks the helper to create/repair the app-owned directory tree.
func (c *Client) Prepare(ctx context.Context, appID string) error {
	_, err := c.Call(ctx, Request{Method: MethodPrepare, AppID: appID})
	return err
}

// Remove asks the helper to delete every app-owned release and runtime file.
// ImportSource promotes the daemon-written inbox slot into apps/<id>/source.
func (c *Client) ImportSource(ctx context.Context, appID string) error {
	_, err := c.Call(ctx, Request{Method: MethodReplaceSource, AppID: appID})
	return err
}

func (c *Client) Remove(ctx context.Context, appID string) error {
	_, err := c.Call(ctx, Request{Method: MethodRemove, AppID: appID})
	return err
}

// RollbackProxy asks the root helper to restore the last nginx backup.
func (c *Client) RollbackProxy(ctx context.Context, stem string) error {
	_, err := c.Call(ctx, Request{Method: MethodProxyRollback, Stem: stem})
	return err
}

func (c *Client) Call(ctx context.Context, req Request) (Response, error) {
	if err := ValidateRequest(req); err != nil {
		return Response{}, err
	}
	conn, err := c.dial(ctx, c.socket)
	if err != nil {
		return Response{}, fmt.Errorf("appctl: dial: %w", err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(requestTimeout(req)))
	}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return Response{}, fmt.Errorf("appctl: encode: %w", err)
	}
	var resp Response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return Response{}, fmt.Errorf("appctl: decode: %w", err)
	}
	if resp.Error != "" {
		return resp, errors.New("appctl: " + resp.Error)
	}
	return resp, nil
}

// ServeUnix accepts JSON requests until ctx is cancelled. Each connection is
// handled sequentially; the helper is intentionally small and serial.
func ServeUnix(ctx context.Context, socket string, handle func(Request) Response) error {
	_ = os.Remove(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer ln.Close()
	// systemd's SocketGroup is lost when the helper recreates the socket in
	// ServeUnix; apply the group/mode here so the daemon can connect.
	_ = os.Chmod(socket, 0o660)
	if group, err := user.LookupGroup("razad"); err == nil {
		if gid, err := strconv.Atoi(group.Gid); err == nil {
			_ = os.Chown(socket, -1, gid)
		}
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go func(c net.Conn) {
			defer c.Close()
			if !peerAllowedHook(c) {
				_ = json.NewEncoder(c).Encode(Response{Error: "unauthorized_peer"})
				return
			}
			var req Request
			if err := json.NewDecoder(io.LimitReader(c, 1<<20)).Decode(&req); err != nil {
				_ = json.NewEncoder(c).Encode(Response{Error: "bad_request"})
				return
			}
			if err := ValidateRequest(req); err != nil {
				_ = json.NewEncoder(c).Encode(Response{Error: "invalid_request"})
				return
			}
			_ = json.NewEncoder(c).Encode(handle(req))
		}(conn)
	}
}

// peerAllowed limits the helper to root and the razad daemon account. Socket
// mode is the first gate; SO_PEERCRED survives a misconfigured group.
var peerAllowedHook = peerAllowed

func peerAllowed(c net.Conn) bool {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *syscall.Ucred
	if err := raw.Control(func(fd uintptr) {
		cred, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || cred == nil {
		return false
	}
	if cred.Uid == 0 {
		return true
	}
	account, err := user.Lookup("razad")
	if err != nil {
		return false
	}
	uid, err := strconv.Atoi(account.Uid)
	return err == nil && int(cred.Uid) == uid
}

func requestTimeout(req Request) time.Duration {
	if req.TimeoutMS > 0 {
		return time.Duration(req.TimeoutMS) * time.Millisecond
	}
	switch req.Method {
	case MethodRunBuild, MethodRunBuildLegacy, MethodMigrate:
		return 15 * time.Minute
	case MethodInstallPackage:
		return 20 * time.Minute
	case MethodProxyApply, MethodProxyRollback:
		return 2 * time.Minute
	default:
		return 30 * time.Second
	}
}
