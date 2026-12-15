package process

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/razad/razad/internal/appctl"
)

// privilegedRunner delegates lifecycle to razad-appctl, which starts every app
// under its own system user. The daemon never gets a path into the app tree.
type privilegedRunner struct {
	client *appctl.Client
}

// NewPrivileged returns a runner backed by the appctl socket.
func NewPrivileged(socket string) Runner {
	return &privilegedRunner{client: appctl.NewClient(socket)}
}

func envMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if ok && key != "" {
			out[key] = value
		}
	}
	return out
}

// Prepare repairs ownership before the daemon writes an upload workdir.
func (r *privilegedRunner) Prepare(ctx context.Context, name string) error {
	return r.client.Prepare(ctx, name)
}

func (r *privilegedRunner) ImportSource(ctx context.Context, name string) error {
	return r.client.ImportSource(ctx, name)
}

func (r *privilegedRunner) Start(ctx context.Context, name, command string, env []string, workDir string) error {
	_, err := r.client.Call(ctx, appctl.Request{
		Method: appctl.MethodStartCurrent, AppID: name, Command: command, Env: envMap(env),
	})
	if err == nil {
		return nil
	}
	// A first upload has no current symlink yet; import apps/<id> once. Any
	// other failure must not fall back, or restart could replace a running
	// release with an empty apps/<id> tree.
	if !strings.Contains(err.Error(), "no current release") {
		return fmt.Errorf("%w: %v", ErrStartFailed, err)
	}
	_, legacyErr := r.client.Call(ctx, appctl.Request{
		Method: appctl.MethodStartLegacy, AppID: name, Command: command, Env: envMap(env),
	})
	if legacyErr != nil {
		return fmt.Errorf("%w: %v", ErrStartFailed, legacyErr)
	}
	return nil
}

// StartRelease imports a specific built deployment into an app-owned release
// and starts it. The daemon passes only the app/deployment IDs and command.
func (r *privilegedRunner) StartRelease(ctx context.Context, name, deploymentID, command string, env []string) error {
	_, err := r.client.Call(ctx, appctl.Request{
		Method: appctl.MethodStartDeployment, AppID: name, DeploymentID: deploymentID,
		Command: command, Env: envMap(env),
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStartFailed, err)
	}
	return nil
}

// Remove deletes the helper-owned app tree after the row is gone.
func (r *privilegedRunner) Remove(ctx context.Context, name string) error {
	return r.client.Remove(ctx, name)
}

func (r *privilegedRunner) Stop(ctx context.Context, name string) error {
	_, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodStop, AppID: name})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStopFailed, err)
	}
	return nil
}

func (r *privilegedRunner) Restart(ctx context.Context, name string) error {
	if _, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodRestart, AppID: name}); err != nil {
		return fmt.Errorf("%w: %v", ErrStartFailed, err)
	}
	return nil
}

func (r *privilegedRunner) Status(ctx context.Context, name string) (ProcessState, error) {
	resp, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodStatus, AppID: name})
	if err != nil {
		return StateUnknown, err
	}
	switch resp.State {
	case "active", "activating":
		return StateRunning, nil
	case "inactive", "deactivating":
		return StateStopped, nil
	case "failed":
		return StateFailed, nil
	default:
		return StateUnknown, nil
	}
}

func (r *privilegedRunner) PID(ctx context.Context, name string) (int, error) {
	resp, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodPID, AppID: name})
	if err != nil {
		return 0, ErrNotRunning
	}
	if resp.PID <= 0 {
		return 0, ErrNotRunning
	}
	return resp.PID, nil
}

var _ Runner = (*privilegedRunner)(nil)

// RunIsolated runs a build or migration command through appctl's sandbox copy.
// It returns combined output and a non-nil error when the command exits non-zero.
func (r *privilegedRunner) RunIsolated(ctx context.Context, appID, command string, env []string) (string, error) {
	resp, err := r.client.Call(ctx, appctl.Request{
		Method: appctl.MethodRunBuildLegacy, AppID: appID, Command: command,
		Env: envMap(env), TimeoutMS: int((15 * time.Minute) / time.Millisecond),
	})
	if err != nil {
		return resp.Output, err
	}
	if resp.ExitCode != 0 {
		return resp.Output, fmt.Errorf("%w: exit code %d", ErrStartFailed, resp.ExitCode)
	}
	return resp.Output, nil
}

// privilegedServiceRunner manages Razad-owned database engines through the
// helper. It shares the socket with app management but uses separate units
// and runs as the razad user, not as an app sandbox user.
type privilegedServiceRunner struct {
	client *appctl.Client
}

// NewPrivilegedService returns a runner for database services via the helper.
func NewPrivilegedService(socket string) Runner {
	return &privilegedServiceRunner{client: appctl.NewClient(socket)}
}

func (r *privilegedServiceRunner) Start(ctx context.Context, name, command string, env []string, workDir string) error {
	return r.StartPort(ctx, name, command, env, workDir, 0, "")
}

// StartPort starts a database service and registers its loopback port in the
// nft set that app UIDs are blocked from reaching.
func (r *privilegedServiceRunner) StartPort(ctx context.Context, name, command string, env []string, workDir string, port int, engine string) error {
	_, err := r.client.Call(ctx, appctl.Request{
		Method: appctl.MethodStartService, AppID: name, Command: command, Env: envMap(env), Port: port, Engine: engine,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStartFailed, err)
	}
	return nil
}

func (r *privilegedServiceRunner) Stop(ctx context.Context, name string) error {
	return r.StopPort(ctx, name, 0)
}

// StopPort stops a database service and removes its nft port element.
func (r *privilegedServiceRunner) StopPort(ctx context.Context, name string, port int) error {
	_, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodStopService, AppID: name, Port: port})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStopFailed, err)
	}
	return nil
}

func (r *privilegedServiceRunner) Restart(ctx context.Context, name string) error {
	return fmt.Errorf("%w: restart requires a command", ErrStartFailed)
}

func (r *privilegedServiceRunner) Status(ctx context.Context, name string) (ProcessState, error) {
	resp, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodStatusService, AppID: name})
	if err != nil {
		return StateUnknown, err
	}
	switch resp.State {
	case "active", "activating":
		return StateRunning, nil
	case "inactive", "deactivating":
		return StateStopped, nil
	case "failed":
		return StateFailed, nil
	default:
		return StateUnknown, nil
	}
}

func (r *privilegedServiceRunner) PID(ctx context.Context, name string) (int, error) {
	resp, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodPIDService, AppID: name})
	if err != nil {
		return 0, ErrNotRunning
	}
	return resp.PID, nil
}

// RemoveService deletes a database service directory and its instance user.
func (r *privilegedServiceRunner) RemoveService(ctx context.Context, name string, port int) error {
	_, err := r.client.Call(ctx, appctl.Request{Method: appctl.MethodRemoveService, AppID: name, Port: port})
	return err
}
