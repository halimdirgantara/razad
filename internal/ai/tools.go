package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/razad/razad/internal/app"
	"github.com/razad/razad/internal/domain"
)

// toolDef pairs the schema the model sees with the Go implementation.
type toolDef struct {
	Spec ToolSpec
	Run  func(ctx context.Context, id Identity, args json.RawMessage) (string, error)
	// OperatorOnly tools are hidden from members and refuse calls without the flag.
	OperatorOnly bool
	// Risky tools change what is running: the loop stages them and waits for
	// the user to confirm in the panel instead of running them inline.
	Risky bool
	// Async tools can take minutes (deploy, job run). Confirming them starts a
	// goroutine and answers immediately, so the panel request does not time out.
	Async bool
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
func (s *Service) tools(id Identity) []toolDef {
	defs := []toolDef{
		{
			Spec: ToolSpec{
				Name:        "list_apps",
				Description: "List the user's applications with id, name, status, runtime, and start command. Call this first unless you already have the app id.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, id Identity, _ json.RawMessage) (string, error) {
				daftar, err := s.apps.ListAll(id.UserID)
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
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Get(id.UserID, in.AppID)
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
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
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
				baris, err := s.apps.Logs(id.UserID, in.AppID, in.Lines)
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
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				daftar, err := s.apps.ListDeployments(id.UserID, in.AppID)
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
				Name:        "check_deploy",
				Description: "Inspect a repository before deploying: runtime, build/start commands, missing host tools, and what Razad will download automatically. Call this before deploying a repository you have not deployed yet.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil || in.AppID == "" {
					return "", errors.New("app_id is required")
				}
				hasil, err := s.apps.CheckDeploy(ctx, id.UserID, in.AppID)
				if err != nil {
					return "", err
				}
				return jason(hasil), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "deploy_app",
				Description: "Deploy an app. Staged for confirmation; once confirmed it runs in the background so long builds do not time out. Call check_deploy first for a repository you have not deployed.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Risky: true,
			Async: true,
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Deploy(ctx, id.UserID, in.AppID)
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
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Restart(ctx, id.UserID, in.AppID)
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
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil {
					return "", fmt.Errorf("app_id is required")
				}
				a, err := s.apps.Stop(ctx, id.UserID, in.AppID)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Stopped %s; status is %s.", a.Name, a.Status), nil
			},
		},
		{
			OperatorOnly: true,
			Spec: ToolSpec{
				Name:        "list_jobs",
				Description: "List background jobs with id, kind, interval, enabled flag, and the last run result.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, id Identity, _ json.RawMessage) (string, error) {
				if err := requireOperator(id); err != nil {
					return "", err
				}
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
			OperatorOnly: true,
			Risky:        true,
			Async:        true,
			Spec: ToolSpec{
				Name:        "run_job",
				Description: "Run a background job immediately, e.g. a backup or a disk check the user asks for.",
				Schema:      skema(map[string]any{"job_id": stringProp("Job id from list_jobs")}, "job_id"),
			},
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				if err := requireOperator(id); err != nil {
					return "", err
				}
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
		{
			Spec: ToolSpec{
				Name:        "list_projects",
				Description: "List the organization's projects with id, name, slug, and app count. Use it to pick a project before creating an app.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, id Identity, _ json.RawMessage) (string, error) {
				if s.projects == nil {
					return "", errors.New("projects are not available")
				}
				daftar, err := s.projects.List(id.UserID, id.OrgID)
				if err != nil {
					return "", err
				}
				ringkas := make([]map[string]any, 0, len(daftar))
				for _, pr := range daftar {
					ringkas = append(ringkas, map[string]any{
						"id": pr.ID, "name": pr.Name, "slug": pr.Slug, "app_count": pr.AppCount,
					})
				}
				return jason(ringkas), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "create_app",
				Description: "Create an application entry. It is not deployed yet; call deploy_app afterwards if the user wants it running. Omit project_id to use the Default Project.",
				Schema: skema(map[string]any{
					"name":       stringProp("Display name, unique enough to recognise"),
					"project_id": stringProp("Project id from list_projects; optional"),
					"runtime":    stringProp("node, bun, go, python, php, ruby, or container"),
					"git_url":    stringProp("Git repository URL; optional for an upload-based app"),
					"start_cmd":  stringProp("Command that starts the app, e.g. npm start"),
				}, "name"),
			},
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					Name      string `json:"name"`
					ProjectID string `json:"project_id"`
					Runtime   string `json:"runtime"`
					GitURL    string `json:"git_url"`
					StartCmd  string `json:"start_cmd"`
				}
				if err := json.Unmarshal(args, &in); err != nil || strings.TrimSpace(in.Name) == "" {
					return "", errors.New("name is required")
				}
				projectID := in.ProjectID
				if projectID == "" && s.projects != nil {
					daftar, err := s.projects.List(id.UserID, id.OrgID)
					if err != nil {
						return "", err
					}
					for _, pr := range daftar {
						if pr.Slug == "default" {
							projectID = pr.ID
							break
						}
					}
					if projectID == "" && len(daftar) > 0 {
						projectID = daftar[0].ID
					}
				}
				a, err := s.apps.Create(id.UserID, id.OrgID, app.CreateAppRequest{
					Name: strings.TrimSpace(in.Name), ProjectID: projectID,
					GitURL: strings.TrimSpace(in.GitURL), Runtime: strings.TrimSpace(in.Runtime),
					StartCmd: strings.TrimSpace(in.StartCmd),
				})
				if err != nil {
					return "", err
				}
				return jason(map[string]string{"id": a.ID, "name": a.Name, "status": a.Status, "runtime": a.Runtime}), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "update_app",
				Description: "Update an app's name, git URL, runtime, or start command. Omitted fields stay unchanged; changes apply on the next deploy or restart.",
				Schema: skema(map[string]any{
					"app_id":    stringProp("Application id"),
					"name":      stringProp("New display name"),
					"git_url":   stringProp("New git URL"),
					"runtime":   stringProp("New runtime"),
					"start_cmd": stringProp("New start command"),
				}, "app_id"),
			},
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID    string  `json:"app_id"`
					Name     *string `json:"name"`
					GitURL   *string `json:"git_url"`
					Runtime  *string `json:"runtime"`
					StartCmd *string `json:"start_cmd"`
				}
				if err := json.Unmarshal(args, &in); err != nil || in.AppID == "" {
					return "", errors.New("app_id is required")
				}
				a, err := s.apps.Update(ctx, id.UserID, in.AppID, app.UpdateAppRequest{
					Name: in.Name, GitURL: in.GitURL, Runtime: in.Runtime, StartCmd: in.StartCmd,
				})
				if err != nil {
					return "", err
				}
				return jason(map[string]string{"id": a.ID, "name": a.Name, "runtime": a.Runtime, "start_cmd": a.StartCmd}), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "set_env",
				Description: "Set one or more environment variables on an app. Values are encrypted at rest and never returned. Changes apply on the next deploy or restart.",
				Schema: skema(map[string]any{
					"app_id": stringProp("Application id"),
					"vars": map[string]any{
						"type": "object", "description": "Key to value map, e.g. {\"NODE_ENV\":\"production\"}",
					},
				}, "app_id", "vars"),
			},
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string            `json:"app_id"`
					Vars  map[string]string `json:"vars"`
				}
				if err := json.Unmarshal(args, &in); err != nil || in.AppID == "" {
					return "", errors.New("app_id is required")
				}
				if len(in.Vars) == 0 {
					return "", errors.New("vars must contain at least one key")
				}
				vars := make([]app.EnvVarInput, 0, len(in.Vars))
				for k, v := range in.Vars {
					if strings.TrimSpace(k) == "" {
						return "", errors.New("environment variable keys cannot be empty")
					}
					vars = append(vars, app.EnvVarInput{Key: k, Value: v})
				}
				if err := s.apps.SetEnvVars(id.UserID, in.AppID, vars); err != nil {
					return "", err
				}
				return fmt.Sprintf("Stored %d environment variable(s). They apply on the next deploy or restart.", len(vars)), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "delete_app",
				Description: "Delete an application and stop its process. This is irreversible; use only when the user explicitly asks.",
				Schema:      skema(map[string]any{"app_id": stringProp("Application id")}, "app_id"),
			},
			Risky: true,
			Run: func(ctx context.Context, id Identity, args json.RawMessage) (string, error) {
				var in struct {
					AppID string `json:"app_id"`
				}
				if err := json.Unmarshal(args, &in); err != nil || in.AppID == "" {
					return "", errors.New("app_id is required")
				}
				if err := s.apps.Delete(ctx, id.UserID, in.AppID); err != nil {
					return "", err
				}
				return "App deleted.", nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "list_databases",
				Description: "List database instances owned by the caller. Credentials are never included.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, id Identity, _ json.RawMessage) (string, error) {
				if s.databases == nil {
					return "", errors.New("databases are not available")
				}
				daftar, err := s.databases.List(id.UserID)
				if err != nil {
					return "", err
				}
				ringkas := make([]map[string]any, 0, len(daftar))
				for _, d := range daftar {
					ringkas = append(ringkas, map[string]any{
						"id": d.ID, "name": d.Name, "engine": d.Engine, "status": d.Status,
						"host": d.Host, "port": d.Port, "database": d.DatabaseName,
					})
				}
				return jason(ringkas), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "list_domains",
				Description: "List the organization's domains with name, target port, TLS flag, and status.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, id Identity, _ json.RawMessage) (string, error) {
				if s.domains == nil {
					return "", errors.New("domains are not available")
				}
				daftar, err := s.domains.List(id.UserID, id.OrgID)
				if err != nil {
					return "", err
				}
				ringkas := make([]map[string]any, 0, len(daftar))
				for _, d := range daftar {
					ringkas = append(ringkas, map[string]any{
						"id": d.ID, "name": d.Name, "target_port": d.TargetPort,
						"tls_enabled": d.TLSEnabled, "status": d.Status,
					})
				}
				return jason(ringkas), nil
			},
		},
		{
			Spec: ToolSpec{
				Name:        "list_certificates",
				Description: "List the organization's TLS certificates with common name, issuer, status, and expiry.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, id Identity, _ json.RawMessage) (string, error) {
				if s.certs == nil {
					return "", errors.New("certificates are not available")
				}
				daftar, err := s.certs.List(id.OrgID)
				if err != nil {
					return "", err
				}
				ringkas := make([]map[string]any, 0, len(daftar))
				for _, c := range daftar {
					ringkas = append(ringkas, map[string]any{
						"id": c.ID, "common_name": c.CommonName, "issuer": c.Issuer,
						"status": c.Status, "expires_at": c.ExpiresAt,
					})
				}
				return jason(ringkas), nil
			},
		},
		{
			OperatorOnly: true,
			Spec: ToolSpec{
				Name:        "list_backups",
				Description: "List the most recent daemon backups. Operator only.",
				Schema:      skema(map[string]any{}),
			},
			Run: func(ctx context.Context, id Identity, _ json.RawMessage) (string, error) {
				if err := requireOperator(id); err != nil {
					return "", err
				}
				if s.backups == nil {
					return "", errors.New("backups are not available")
				}
				daftar, err := s.backups.List(10)
				if err != nil {
					return "", err
				}
				ringkas := make([]map[string]any, 0, len(daftar))
				for _, b := range daftar {
					ringkas = append(ringkas, map[string]any{
						"id": b.ID, "kind": b.Kind, "filename": b.Filename,
						"size_bytes": b.SizeBytes, "status": b.Status, "created_at": b.CreatedAt,
					})
				}
				return jason(ringkas), nil
			},
		},
	}
	if id.Operator {
		return defs
	}
	filtered := make([]toolDef, 0, len(defs))
	for _, d := range defs {
		if !d.OperatorOnly {
			filtered = append(filtered, d)
		}
	}
	return filtered
}

func requireOperator(id Identity) error {
	if !id.Operator {
		return errors.New("operator access required for daemon-wide resources")
	}
	return nil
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
