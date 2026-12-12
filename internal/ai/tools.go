package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/razad/razad/internal/domain"
)

// toolDef pairs the schema the model sees with the Go implementation.
type toolDef struct {
	Spec ToolSpec
	Run  func(ctx context.Context, userID string, args json.RawMessage) (string, error)
	// Risky tools change what is running: the loop stages them and waits for
	// the user to confirm in the panel instead of running them inline.
	Risky bool
}

func skema(props map[string]any, wajib ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(wajib) > 0 {
		s["required"] = wajib
	}
	return s
}

func stringProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

// tools is the assistant's registry. Every call runs with the signed-in
// user's identity, so the same ownership and policy checks apply as in the
// panel.
func (s *Service) tools() []toolDef {
	return []toolDef{
		{
			Spec: ToolSpec{
				Name:        "list_apps",
				Description: "List the user's applications with id, name, status, runtime, and start command. Call this first unless you already have the app id.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, userID string, _ json.RawMessage) (string, error) {
				daftar, err := s.apps.ListAll(userID)
				if err != nil {
					return "", err
				}
				ringkas := make([]map[string]string, 0, len(daftar))
				for _, a := range daftar {
					ringkas = append(ringkas, ringkasApp(a))
				}
				return jason(ringkas), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "get_app",
				Description: "Read one application in full: status, runtime, git URL, build and start commands.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Run: func(ctx context.Context, userID string, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Get(userID, in.AppID)
				if err != nil {
					return "", fmt.Errorf("app not found for this user: %w", err)
				}
				return jason(a), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "app_logs",
				Description: "Read the tail of an app's log. Ask for a specific app id; 80 lines is usually enough.",
				Schema: skema(map[string]any{
					"app_id": stringProp("Application id"),
					"lines":  map[string]any{"type": "integer", "description": "How many lines, 1-500. Default 80."},
				}, "app_id"),
			},
			Run: func(ctx context.Context, userID string, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
					Lines int    `json:"lines"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				if in.Lines <= 0 {
					in.Lines = 80
				}
				if in.Lines > 500 {
					in.Lines = 500
				}
				baris, err := s.apps.Logs(userID, in.AppID, in.Lines)
				if err != nil {
					return "", err
				}
				if len(baris) == 0 {
					return "The app has no log output yet.", nil
				}
				return potongString(strings.Join(baris, "\n"), 6000), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "list_deployments",
				Description: "List recent deployment attempts for one app, newest first, with status and the last log line.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Run: func(ctx context.Context, userID string, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				daftar, err := s.apps.ListDeployments(userID, in.AppID)
				if err != nil {
					return "", err
				}
				sort.SliceStable(daftar, func(i, j int) bool { return daftar[i].CreatedAt.After(daftar[j].CreatedAt) })
				if len(daftar) > 10 {
					daftar = daftar[:10]
				}
				ringkas := make([]map[string]string, 0, len(daftar))
				for _, d := range daftar {
					ringkas = append(ringkas, map[string]string{
						"id": d.ID, "version": d.Version, "status": d.Status,
						"created_at": d.CreatedAt.Format("2006-01-02 15:04:05"),
						"log_tail":   ekor(d.Log, 200),
					})
				}
				return jason(ringkas), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "deploy_app",
				Description: "Run the deploy pipeline for an app. Use only when the user explicitly asks to deploy or redeploy. The call returns after the pipeline finishes and may take a while.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Risky: true,
			Run: func(ctx context.Context, userID string, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Deploy(ctx, userID, in.AppID)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Deploy finished. App %s is now %s.", a.Name, a.Status), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "restart_app",
				Description: "Restart a running app process, for example after it crashed or a log shows it is wedged.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Risky: true,
			Run: func(ctx context.Context, userID string, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Restart(ctx, userID, in.AppID)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Restarted %s; status is %s.", a.Name, a.Status), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "stop_app",
				Description: "Stop a running app. This takes the site down; use only when the user asks.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Risky: true,
			Run: func(ctx context.Context, userID string, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Stop(ctx, userID, in.AppID)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Stopped %s; status is %s.", a.Name, a.Status), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "list_jobs",
				Description: "List background jobs with id, kind, interval, enabled flag, and the last run result.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, userID string, _ json.RawMessage) (string, error) {
				daftar, err := s.jobs.List()
				if err != nil {
					return "", err
				}
				ringkas := make([]map[string]any, 0, len(daftar))
				for _, j := range daftar {
					ringkas = append(ringkas, map[string]any{
						"id": j.ID, "name": j.Name, "kind": j.Kind,
						"interval_seconds": j.IntervalSeconds, "enabled": j.Enabled,
					})
				}
				return jason(ringkas), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "run_job",
				Description: "Run a background job immediately, e.g. a backup or a disk check the user asks for.",
				Schema:      skema(map[string]any{"job_id": stringProp("Job id from list_jobs")}, "job_id"),
			},
			Run: func(ctx context.Context, userID string, args json.RawMessage) (string, error) {
				var in struct {
					JobID string `json:"job_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("job_id is required")
				}
				run, err := s.jobs.RunNow(ctx, in.JobID)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Job run %s finished with status %s.", run.ID, run.Status), nil
			},
		},
	}
}

func ringkasApp(a domain.App) map[string]string {
	return map[string]string{
		"id": a.ID, "name": a.Name, "status": a.Status, "runtime": a.Runtime,
		"start_cmd": a.StartCmd, "updated_at": a.UpdatedAt.Format("2006-01-02 15:04"),
	}
}

func jason(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func ekor(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

func potongString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…(truncated)"
}
