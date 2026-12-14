package process

import (
	"context"
	"fmt"
	"strings"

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

func (r *privilegedRunner) Start(ctx context.Context, name, command string, env []string, workDir string) error {
	_, err := r.client.Call(ctx, appctl.Request{
		Method: appctl.MethodStartCurrent, AppID: name, Command: command, Env: envMap(env),
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrStartFailed, err)
	}
	return nil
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
