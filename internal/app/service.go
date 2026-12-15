package app

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/razad/razad/internal/audit"
	"github.com/razad/razad/internal/crypto"
	"github.com/razad/razad/internal/domain"
	"github.com/razad/razad/internal/process"
	"github.com/razad/razad/internal/requestctx"
	runtimepkg "github.com/razad/razad/internal/runtime"
	"github.com/razad/razad/internal/toolchain"
)

var (
	ErrNotFound           = errors.New("app: not found")
	ErrNotRunning         = errors.New("app: not running")
	ErrAccessDenied       = errors.New("app: access denied")
	ErrProjectUnavailable = errors.New("app: no accessible project found for user")
	ErrInvalidName        = errors.New("app: name is required")
	ErrInvalidRuntime     = errors.New("app: runtime must be one of node, bun, go, python, php, ruby, container, unknown")
	ErrInvalidGitURL      = errors.New("app: git URL must start with http://, https://, ssh://, or git@")
	ErrUploadGitApp       = errors.New("app: upload is not available for a Git-backed app")
)

// runtimePilihan is the set an app may be pinned to. Empty means "let the
// detector decide", which is stored as unknown on the next deploy.
var runtimePilihan = map[string]bool{
	"": true, "unknown": true, "node": true, "bun": true,
	"go": true, "python": true, "php": true, "ruby": true, "container": true,
}

// UpdateAppRequest carries a partial edit. Omitted fields keep their value.
type UpdateAppRequest struct {
	Name     *string `json:"name,omitempty"`
	GitURL   *string `json:"git_url,omitempty"`
	Runtime  *string `json:"runtime,omitempty"`
	StartCmd *string `json:"start_cmd,omitempty"`
}

type LogStreamer interface {
	WatchApp(appID string)
	UnwatchApp(appID string)
}

// Service handles app management business logic.
type Service struct {
	gitToken      string
	operatorCheck func(string) bool
	allowLocalGit bool // test-only; never set from production config
	tools         *toolchain.Manager
	repo          *Repository
	proc          process.Runner
	enc           *crypto.Encrypter
	audit         *audit.Service
	dataDir       string
	logStreams    LogStreamer
	policyGuard   PolicyGuard
	deployFailed  func(appID, appName, deploymentID, message string)
}

// NewService creates an app service.
func NewService(repo *Repository, proc process.Runner, enc *crypto.Encrypter, dataDir string) *Service {
	return &Service{
		repo:    repo,
		proc:    proc,
		enc:     enc,
		dataDir: dataDir,
	}
}

// Reconcile marks apps whose row says running but whose runtime process is gone
// as stopped. It runs once at startup; without it a daemon restart leaves the
// panel claiming processes that no longer exist.
func (s *Service) Reconcile(ctx context.Context) {
	apps, err := s.repo.ListRunningAll()
	if err != nil {
		slog.Warn("reconcile: cannot list running apps", "error", err)
		return
	}
	for _, a := range apps {
		state, err := s.proc.Status(ctx, a.ID)
		if err == nil && state == process.StateRunning {
			continue
		}
		if err := s.repo.UpdateStatus(a.ID, "stopped"); err != nil {
			slog.Warn("reconcile: cannot update app", "app", a.ID, "error", err)
			continue
		}
		slog.Info("reconcile: app is not running", "app", a.ID, "state", state, "error", err)
	}
}

// SetAuditor attaches an audit recorder to the service.
func (s *Service) SetAuditor(auditor *audit.Service) {
	s.audit = auditor
}

// releaseStarter is implemented by the privileged runner. It imports a built
// staging directory into an app-owned release instead of asking the daemon to
// promote it into the shared app tree.
type releaseStarter interface {
	StartRelease(ctx context.Context, name, deploymentID, command string, env []string) error
}

// SetDeployFailureHook registers what to do when a deploy fails. The hook runs
// in its own goroutine so notifications never delay the deploy response.
// SetGitToken supplies a token for private HTTPS clones. It is only used as a
// git URL rewrite so the token never appears in argv or log lines.
func (s *Service) SetGitToken(token string) { s.gitToken = strings.TrimSpace(token) }

// SetOperatorCheck lets the service decide whether a caller may use the shared
// Git token. Without it, no clone uses the operator credential.
func (s *Service) SetOperatorCheck(check func(userID string) bool) { s.operatorCheck = check }

func (s *Service) mayUseGitToken(userID string) bool {
	return s.operatorCheck != nil && s.operatorCheck(userID)
}

// SetToolchain enables downloading Node.js and Composer into the data dir.
func (s *Service) SetToolchain(m *toolchain.Manager) { s.tools = m }

func (s *Service) SetDeployFailureHook(f func(appID, appName, deploymentID, message string)) {
	s.deployFailed = f
}

// SetLogStreamer attaches a log streamer to the service.
// PolicyGuard answers whether the organization may start another app. The
// policies service implements it; keeping it an interface here avoids an import
// cycle between app and policies.
type PolicyGuard interface {
	CheckStart(orgID, runtime string, running int) error
}

// SetPolicyGuard installs the organization guard consulted before deploy and
// restart.
func (s *Service) SetPolicyGuard(g PolicyGuard) { s.policyGuard = g }

func (s *Service) SetLogStreamer(streamer LogStreamer) {
	s.logStreams = streamer
}

// periksaKebijakan asks the organization guard before starting anything. A
// context without an organization (background jobs) is not blocked here; the
// HTTP handlers enforce the same policies for user-initiated actions.
func (s *Service) periksaKebijakan(ctx context.Context, runtime string) error {
	if s.policyGuard == nil {
		return nil
	}
	orgID := requestctx.OrgID(ctx)
	if orgID == "" {
		return nil
	}
	running, err := s.repo.CountRunningInOrg(orgID)
	if err != nil {
		return err
	}
	return s.policyGuard.CheckStart(orgID, runtime, running)
}

func (s *Service) recordAudit(ctx context.Context, actorID, action, entityType, entityID string, metadata map[string]any) {
	if s.audit == nil {
		return
	}
	if err := s.audit.Record(ctx, actorID, action, entityType, entityID, metadata); err != nil {
		slog.Warn("audit write failed", "action", action, "entity_type", entityType, "entity_id", entityID, "error", err)
	}
}

// Create creates a new application record.
func (s *Service) validGitURL(raw string) bool {
	url := strings.TrimSpace(raw)
	if url == "" {
		return true
	}
	if strings.HasPrefix(url, "file://") {
		return s.allowLocalGit
	}
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") ||
		strings.HasPrefix(url, "ssh://") || strings.HasPrefix(url, "git@")
}

func (s *Service) Create(userID, orgID string, req CreateAppRequest) (*domain.App, error) {
	if req.Name == "" {
		return nil, fmt.Errorf("app: name is required")
	}
	if !s.validGitURL(req.GitURL) {
		return nil, ErrInvalidGitURL
	}
	projectID := req.ProjectID
	if projectID == "" {
		projectID = "default"
	}

	runtime := req.Runtime
	startCmd := req.StartCmd

	app, err := s.repo.CreateForUser(userID, orgID, projectID, req.Name, req.GitURL, runtime, startCmd)
	if err != nil {
		return nil, err
	}
	s.recordAudit(context.Background(), userID, "app.create", "app", app.ID, map[string]any{
		"project_id": app.ProjectID,
		"name":       app.Name,
	})
	return app, nil
}

// Get retrieves an app by ID for the given user.
func (s *Service) Get(userID, id string) (*domain.App, error) {
	app, err := s.repo.FindByIDForUser(userID, id)
	if err != nil {
		return nil, ErrNotFound
	}
	return app, nil
}

// Update edits the mutable fields of an app. Name, git URL, runtime, and the
// start command only affect the next deploy or restart; a running process is
// not touched here so the caller can decide when to redeploy.
func (s *Service) Update(ctx context.Context, userID, appID string, req UpdateAppRequest) (*domain.App, error) {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return nil, ErrNotFound
	}

	diubah := map[string]any{}
	if req.Name != nil {
		nama := strings.TrimSpace(*req.Name)
		if nama == "" {
			return nil, ErrInvalidName
		}
		req.Name = &nama
		diubah["name"] = nama
	}
	if req.Runtime != nil {
		runtimeName := strings.ToLower(strings.TrimSpace(*req.Runtime))
		if !runtimePilihan[runtimeName] {
			return nil, ErrInvalidRuntime
		}
		req.Runtime = &runtimeName
		diubah["runtime"] = runtimeName
	}
	if req.GitURL != nil {
		url := strings.TrimSpace(*req.GitURL)
		if !s.validGitURL(url) {
			return nil, ErrInvalidGitURL
		}
		req.GitURL = &url
		diubah["git_url"] = url
	}
	if req.StartCmd != nil {
		cmd := strings.TrimSpace(*req.StartCmd)
		req.StartCmd = &cmd
		diubah["start_cmd"] = cmd
	}

	if err := s.repo.UpdateDetails(appID, req.Name, req.GitURL, req.Runtime, req.StartCmd); err != nil {
		return nil, err
	}
	if len(diubah) > 0 {
		s.recordAudit(ctx, userID, "app.update", "app", appID, diubah)
	}
	return s.repo.FindByIDForUser(userID, appID)
}

// ListAll returns apps visible to the given user.
func (s *Service) ListAll(userID string) ([]domain.App, error) {
	return s.repo.ListAllForUser(userID)
}

// ListByProject returns all apps in a project.
func (s *Service) ListByProject(userID, projectID string) ([]domain.App, error) {
	return s.repo.ListByProjectForUser(userID, projectID)
}

// Deploy triggers a deployment for the given app.
func (s *Service) Deploy(ctx context.Context, userID, appID string) (*domain.App, error) {
	return s.deploy(ctx, userID, appID, "latest", "")
}

// RollbackDeploy runs the pipeline for a deployment row that the deployments
// module already created, so a rollback produces a real deployment instead of
// a row that stays pending forever.
func (s *Service) RollbackDeploy(ctx context.Context, userID, appID, deploymentID, version string) (*domain.App, error) {
	return s.deploy(ctx, userID, appID, version, deploymentID)
}

func (s *Service) deploy(ctx context.Context, userID, appID, version, deploymentID string) (*domain.App, error) {
	app, err := s.repo.FindByIDForUser(userID, appID)
	if err != nil {
		return nil, ErrNotFound
	}

	if err := s.periksaKebijakan(ctx, app.Runtime); err != nil {
		return nil, err
	}

	if err := s.repo.UpdateStatus(appID, "deploying"); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, userID, "app.deploy.start", "app", appID, map[string]any{
		"status": "deploying", "version": version,
	})

	var deployment *domain.AppDeployment
	if deploymentID != "" {
		// Baris sudah dibuat pemanggil; tandai berjalan tanpa membuat duplikat.
		_ = s.repo.UpdateDeploymentStatus(deploymentID, "running", "Preparing deployment workspace")
		deployment = &domain.AppDeployment{ID: deploymentID, AppID: appID, Version: version}
	} else {
		deployment, err = s.repo.CreateDeployment(appID, version)
		if err != nil {
			s.repo.UpdateStatus(appID, "failed")
			return nil, err
		}
		_ = s.repo.UpdateDeploymentStatus(deployment.ID, "running", "Preparing deployment workspace")
	}

	// Repair helper-owned ownership before the daemon writes apps/<id>.
	if preparer, ok := s.proc.(interface {
		Prepare(context.Context, string) error
	}); ok {
		if err := preparer.Prepare(ctx, appID); err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("prepare ownership: %v", err))
		}
	}

	// Uploaded apps keep their workdir: deleting it would destroy the only
	// copy of the source, because fetchSource is a no-op without a git URL.
	workDir := filepath.Join(s.dataDir, "apps", appID)
	var stageDir string
	if app.SourceType == "upload" && app.GitURL == "" {
		if workDir, err = s.ensureAppDir(appID); err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("prepare workspace: %v", err))
		}
	} else {
		// Clone/build into a staging directory so a failed clone never removes
		// the release that is still serving traffic.
		stageDir = filepath.Join(s.dataDir, "apps", appID+".stage-"+deployment.ID)
		if _, ok := s.proc.(releaseStarter); ok {
			stageDir = filepath.Join(s.dataDir, "inbox", appID, "release", deployment.ID)
		}
		if err := os.RemoveAll(stageDir); err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("prepare workspace: %v", err))
		}
		if err := os.MkdirAll(stageDir, 0o700); err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("prepare workspace: %v", err))
		}
		defer os.RemoveAll(stageDir) // no-op after a successful promote
		workDir = stageDir
	}

	if s.logStreams != nil {
		s.logStreams.WatchApp(appID)
	}

	logParts := []string{fmt.Sprintf("Preparing deployment in %s", workDir)}
	if err := s.fetchSource(ctx, app.GitURL, workDir, s.mayUseGitToken(userID)); err != nil {
		return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("clone: %v", err))
	}
	if app.GitURL != "" {
		logParts = append(logParts, fmt.Sprintf("Cloned source from %s", app.GitURL))
	}

	env, err := s.loadDeployedEnv(appID)
	if err != nil {
		return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("load env: %v", err))
	}
	buildCommand, startCommand, toolEnv, project, err := s.prepareProject(ctx, appID, workDir, app)
	if err != nil {
		return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("prepare: %v", err))
	}
	if project.Runtime != "" {
		logParts = append(logParts, fmt.Sprintf("Resolved runtime: %s", project.Runtime))
	}
	if project.HasPackageJSON {
		logParts = append(logParts, "Detected package.json")
	}

	if buildCommand != "" {
		if output, err := s.runCommandFor(ctx, appID, buildCommand, workDir, mergeEnv(env, toolEnv)); err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("build: %v\n%s", err, output))
		}
		logParts = append(logParts, fmt.Sprintf("Build succeeded: %s", buildCommand))
	}
	if project.HasArtisan {
		laravelEnv, err := s.bootstrapLaravel(appID, app.Port, s.repo.PrimaryDomainURL(appID), workDir)
		if err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("laravel env: %v", err))
		}
		env = mergeEnv(env, laravelEnv)
		if output, err := s.migrateLaravelFor(ctx, appID, workDir, phpForProject(project.PhpConstraint), mergeEnv(env, toolEnv)); err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("migrate: %v\n%s", err, output))
		}
		logParts = append(logParts, "Laravel env prepared and migrations applied")
	}
	if startCommand == "" {
		return nil, s.failDeployment(appID, deployment.ID, "start: no start command configured")
	}

	// Instance lama harus berhenti dulu: kalau tidak, port tetap dipegang dan
	// start baru langsung mati (gejala: "start verification: process not running").
	if err := s.proc.Stop(ctx, appID); err != nil {
		slog.Debug("deploy: no previous process to stop", "app", appID, "error", err)
	} else {
		logParts = append(logParts, "Stopped previous instance")
	}
	startEnv := mergeEnv(env, toolEnv)
	if startEnv == nil {
		startEnv = map[string]string{}
	}
	if app.Port > 0 {
		startEnv["PORT"] = fmt.Sprintf("%d", app.Port)
	}
	startedByHelper := false
	if stageDir != "" {
		if starter, ok := s.proc.(releaseStarter); ok {
			if err := starter.StartRelease(ctx, appID, deployment.ID, startCommand, flattenEnv(startEnv)); err != nil {
				return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("start: %v", err))
			}
			startedByHelper = true
		} else {
			if err := s.promoteStage(appID, stageDir); err != nil {
				return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("promote release: %v", err))
			}
			workDir = filepath.Join(s.dataDir, "apps", appID)
		}
	}

	if !startedByHelper {
		slog.Info("deploy: starting app", "app", appID, "cmd", startCommand)
		if err := s.proc.Start(ctx, appID, startCommand, flattenEnv(startEnv), workDir); err != nil {
			return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("start: %v", err))
		}
	}
	if err := s.verifyStarted(ctx, appID); err != nil {
		return nil, s.failDeployment(appID, deployment.ID, fmt.Sprintf("start verification: %v", err))
	}

	logParts = append(logParts, fmt.Sprintf("Started: %s", startCommand))
	if err := s.repo.UpdateDeploymentStatus(deployment.ID, "success", strings.Join(logParts, "\n")); err != nil {
		return nil, err
	}
	if err := s.repo.UpdateStatus(appID, "running"); err != nil {
		return nil, err
	}

	updated, _ := s.repo.FindByIDForUser(userID, appID)
	return updated, nil
}

func redact(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "***")
}

// ensureAppDir returns the app workdir without deleting uploaded source.
func (s *Service) ensureAppDir(appID string) (string, error) {
	dir := filepath.Join(s.dataDir, "apps", appID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// promoteStage replaces the current workdir with a fully built staging dir,
// keeping the previous one as .prev for diagnosis/restore.
func (s *Service) promoteStage(appID, stageDir string) error {
	target := filepath.Join(s.dataDir, "apps", appID)
	prev := target + ".prev"
	if err := os.RemoveAll(prev); err != nil {
		return err
	}
	if _, err := os.Stat(target); err == nil {
		if err := os.Rename(target, prev); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stageDir, target); err != nil {
		// Best-effort restore so the old release is still on disk.
		_ = os.Rename(prev, target)
		return err
	}
	return nil
}

func (s *Service) gitTokenEnv() []string {
	if s.gitToken == "" {
		return nil
	}
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=url.https://x-access-token:" + s.gitToken + "@github.com/.insteadOf",
		"GIT_CONFIG_VALUE_0=https://github.com/",
	}
}

func (s *Service) fetchSource(ctx context.Context, gitURL, workDir string, allowToken bool) error {
	if gitURL == "" {
		return nil
	}
	if err := os.RemoveAll(workDir); err != nil {
		return err
	}
	parent := filepath.Dir(workDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", "--", gitURL, workDir)
	if allowToken && s.gitToken != "" && strings.HasPrefix(gitURL, "https://github.com/") {
		// The rewrite keeps the token out of argv; git reads it from the
		// environment only for this child process.
		cmd.Env = append(os.Environ(), s.gitTokenEnv()...)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git clone failed: %w\n%s", err, redact(string(output), s.gitToken))
	}
	entries, err := os.ReadDir(workDir)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("git clone produced an empty workdir")
	}
	return nil
}

func (s *Service) resolveRuntimeConfig(app *domain.App, workDir string) (runtimepkg.RuntimeResult, string, string, error) {
	detector := runtimepkg.New()
	result, err := detector.Detect(workDir, app.Runtime)
	if err != nil {
		return runtimepkg.RuntimeResult{}, "", "", err
	}
	buildCommand := ""
	if app.GitURL != "" {
		buildCommand = result.BuildCommand
	}
	startCommand := app.StartCmd
	if startCommand == "" {
		startCommand = result.StartCommand
	}
	return result, buildCommand, startCommand, nil
}

// isolatedRunner is implemented by process.privilegedRunner. Keeping it as a
// local interface avoids widening process.Runner and its test fakes.
type isolatedRunner interface {
	RunIsolated(ctx context.Context, appID, command string, env []string) (string, error)
}

func (s *Service) runCommandFor(ctx context.Context, appID, command, workDir string, env map[string]string) (string, error) {
	if iso, ok := s.proc.(isolatedRunner); ok && appID != "" {
		out, err := iso.RunIsolated(ctx, appID, command, flattenEnv(env))
		return s.redactOutput(out), err
	}
	return s.runCommand(ctx, command, workDir, env)
}

func (s *Service) runCommand(ctx context.Context, command, workDir string, env map[string]string) (string, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-lc", command)
	cmd.Dir = workDir
	// Builds and package scripts are app code. They must never inherit the
	// daemon environment, even when the app has no env vars of its own.
	cmd.Env = process.EnvironmentForApp(workDir, flattenEnv(env))
	out, err := cmd.CombinedOutput()
	return s.redactOutput(string(out)), err
}

// redactOutput removes the shared Git token and known daemon secrets from any
// build/migrate output before it reaches a deployment row or notification.
func (s *Service) redactOutput(text string) string {
	text = redact(text, s.gitToken)
	for _, key := range []string{"RAZAD_SECRET_KEY", "RAZAD_GIT_TOKEN", "RAZAD_ADMIN_PASSWORD"} {
		if value := os.Getenv(key); value != "" {
			text = redact(text, value)
		}
	}
	return text
}

func (s *Service) loadDeployedEnv(appID string) (map[string]string, error) {
	stored, err := s.repo.ListEnvVarsWithValues(appID)
	if err != nil {
		return nil, err
	}
	if len(stored) == 0 {
		return nil, nil
	}
	env := make(map[string]string, len(stored))
	for _, item := range stored {
		decrypted, err := s.enc.Decrypt(item.Value)
		if err != nil {
			return nil, fmt.Errorf("decrypt %s: %w", item.Key, err)
		}
		env[item.Key] = string(decrypted)
	}
	return env, nil
}

func mergeEnv(base, extra map[string]string) map[string]string {
	if len(extra) == 0 {
		return base
	}
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func flattenEnv(env map[string]string) []string {
	pairs := make([]string, 0, len(env))
	for k, v := range env {
		pairs = append(pairs, k+"="+v)
	}
	return pairs
}

func (s *Service) verifyStarted(ctx context.Context, appID string) error {
	time.Sleep(250 * time.Millisecond)
	state, err := s.proc.Status(ctx, appID)
	if err != nil {
		return err
	}
	if state != process.StateRunning {
		return fmt.Errorf("process not running after start (state=%s)", state)
	}
	return nil
}

func (s *Service) failDeployment(appID, deploymentID, message string) error {
	message = s.redactOutput(message)
	_ = s.repo.UpdateDeploymentStatus(deploymentID, "failed", message)
	_ = s.repo.UpdateStatus(appID, "failed")

	if hook := s.deployFailed; hook != nil {
		nama, err := s.repo.NameByID(appID)
		if err != nil {
			nama = appID
		}
		go hook(appID, nama, deploymentID, message)
	}
	return fmt.Errorf("app: deploy failed: %s", message)
}

// Stop stops a running application.
func (s *Service) Stop(ctx context.Context, userID, appID string) (*domain.App, error) {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return nil, ErrNotFound
	}
	if err := s.proc.Stop(ctx, appID); err != nil {
		return nil, fmt.Errorf("app: stop: %w", err)
	}
	if err := s.repo.UpdateStatus(appID, "stopped"); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, userID, "app.stop", "app", appID, map[string]any{"status": "stopped"})
	return s.repo.FindByIDForUser(userID, appID)
}

// Restart restarts a running application.
func (s *Service) Restart(ctx context.Context, userID, appID string) (*domain.App, error) {
	app, err := s.repo.FindByIDForUser(userID, appID)
	if err != nil {
		return nil, ErrNotFound
	}

	if err := s.periksaKebijakan(ctx, app.Runtime); err != nil {
		return nil, err
	}

	// Stop first, then Start from current. Calling Runner.Restart would ask
	// systemd to restart a unit that may be failed or absent and never reach
	// the import/current logic; a failed unit answers exit status 5.
	if s.proc != nil {
		if err := s.proc.Stop(ctx, appID); err != nil {
			slog.Debug("restart: no previous process", "app", appID, "error", err)
		}
	}
	if s.logStreams != nil {
		s.logStreams.WatchApp(appID)
	}
	s.recordAudit(ctx, userID, "app.restart", "app", appID, map[string]any{"status": "restarting"})

	startCmd := normalizeStartCommand(app.StartCmd)
	if startCmd == "" {
		startCmd = "echo 'no start command'"
	}

	appDir := filepath.Join(s.dataDir, "apps", appID)
	env, err := s.loadDeployedEnv(appID)
	if err != nil {
		s.repo.UpdateStatus(appID, "failed")
		return nil, fmt.Errorf("app: restart load env: %w", err)
	}
	if s.logStreams != nil {
		s.logStreams.WatchApp(appID)
	}
	if app.Port > 0 {
		if env == nil {
			env = map[string]string{}
		}
		env["PORT"] = fmt.Sprintf("%d", app.Port)
	}
	if err := s.proc.Start(ctx, appID, startCmd, flattenEnv(env), appDir); err != nil {
		s.repo.UpdateStatus(appID, "failed")
		return nil, fmt.Errorf("app: restart start: %w", err)
	}

	s.repo.UpdateStatus(appID, "running")
	return s.repo.FindByIDForUser(userID, appID)
}

// Delete removes an application.
func (s *Service) Delete(ctx context.Context, userID, appID string) error {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return ErrNotFound
	}
	if s.proc != nil {
		_ = s.proc.Stop(ctx, appID)
	}
	if s.logStreams != nil {
		s.logStreams.UnwatchApp(appID)
	}
	s.recordAudit(ctx, userID, "app.delete", "app", appID, nil)
	if err := s.repo.Delete(appID); err != nil {
		return err
	}
	// The helper owns the releases/logs/env/data tree when privileged. Ask it
	// first; ignored errors here are how orphaned app files survived delete.
	if remover, ok := s.proc.(interface {
		Remove(context.Context, string) error
	}); ok {
		if err := remover.Remove(ctx, appID); err != nil {
			return fmt.Errorf("app: delete files: %w", err)
		}
	}
	// The row is gone, so every path derived from the app id is unreachable.
	// Remove daemon-owned staging as well; otherwise deleted apps keep source.
	s.removeAppFiles(appID)
	return nil
}

func (s *Service) removeAppFiles(appID string) {
	paths := []string{
		filepath.Join(s.dataDir, "apps", appID),
		filepath.Join(s.dataDir, "apps", appID+".prev"),
		filepath.Join(s.dataDir, "apps", appID+".upload-old"),
		filepath.Join(s.dataDir, "appenv", appID+".env"),
		filepath.Join(s.dataDir, "appdata", appID+".sqlite"),
		filepath.Join(s.dataDir, "logs", appID),
	}
	for _, path := range paths {
		_ = os.RemoveAll(path)
	}
	if stages, err := filepath.Glob(filepath.Join(s.dataDir, "apps", appID+".stage-*")); err == nil {
		for _, path := range stages {
			_ = os.RemoveAll(path)
		}
	}
}

// MaxUploadBytes is the hard cap on uploaded archive size.
const MaxUploadBytes = 100 << 20 // 100 MiB

// Extraction limits stop a small compressed archive from exhausting the disk
// or inode table.
const (
	MaxExtractedBytes = 300 << 20
	MaxArchiveEntries = 10000
)

// UploadSource accepts a tar.gz or zip archive and extracts it into the app
// work directory. The app's source_type is set to "upload" so subsequent
// deploys use the cached workspace.
func (s *Service) UploadSource(userID, appID, filename string, body io.Reader, size int64) (*domain.App, error) {
	app, err := s.repo.FindByIDForUser(userID, appID)
	if err != nil {
		return nil, ErrNotFound
	}
	if app.GitURL != "" {
		return nil, ErrUploadGitApp
	}
	if preparer, ok := s.proc.(interface {
		Prepare(context.Context, string) error
	}); ok {
		if err := preparer.Prepare(context.Background(), appID); err != nil {
			return nil, fmt.Errorf("app: prepare ownership: %w", err)
		}
	}
	if size > MaxUploadBytes {
		return nil, fmt.Errorf("app: upload too large (%d > %d bytes)", size, MaxUploadBytes)
	}

	// Extract in the daemon-owned inbox; the helper imports it into the app
	// tree. Without the helper (local/dev runner) fall back to apps/<id>.
	importer, privileged := s.proc.(interface {
		ImportSource(context.Context, string) error
	})
	workRoot := filepath.Join(s.dataDir, "apps")
	if privileged {
		workRoot = filepath.Join(s.dataDir, "inbox", appID)
	}
	if err := os.MkdirAll(workRoot, 0o700); err != nil {
		return nil, fmt.Errorf("app: prepare workdir: %w", err)
	}
	tmpRoot, err := os.MkdirTemp(workRoot, "upload-")
	if err == nil {
		_ = os.Chmod(tmpRoot, 0o700)
	}
	if err != nil {
		return nil, fmt.Errorf("app: prepare workdir: %w", err)
	}
	defer os.RemoveAll(tmpRoot)

	archivePath := filepath.Join(tmpRoot, "archive")
	if err := writeToTemp(archivePath, body); err != nil {
		return nil, fmt.Errorf("app: write upload: %w", err)
	}
	sourceDir := filepath.Join(tmpRoot, "source")
	if err := os.MkdirAll(sourceDir, 0o700); err != nil {
		return nil, fmt.Errorf("app: prepare workdir: %w", err)
	}
	if err := extractArchive(archivePath, filename, sourceDir); err != nil {
		return nil, fmt.Errorf("app: extract archive: %w", err)
	}
	if entries, err := os.ReadDir(sourceDir); err == nil && len(entries) == 0 {
		return nil, fmt.Errorf("app: archive contained no files")
	}

	if privileged {
		inboxSource := filepath.Join(workRoot, "source")
		_ = os.RemoveAll(inboxSource)
		if err := os.Rename(sourceDir, inboxSource); err != nil {
			return nil, fmt.Errorf("app: stage inbox source: %w", err)
		}
		if err := importer.ImportSource(context.Background(), appID); err != nil {
			return nil, fmt.Errorf("app: import source: %w", err)
		}
	} else {
		target := filepath.Join(s.dataDir, "apps", appID)
		if err := replaceSourceEntries(target, sourceDir); err != nil {
			return nil, fmt.Errorf("app: replace source: %w", err)
		}
	}

	if err := s.repo.SetSourceType(appID, "upload"); err != nil {
		return nil, err
	}
	s.recordAudit(context.Background(), userID, "app.upload", "app", appID, map[string]any{
		"filename": filename, "bytes": size,
	})
	return s.repo.FindByIDForUser(userID, appID)
}

// replaceSourceEntries swaps the top-level upload source while preserving the
// helper-owned runtime tree (releases/, shared/, source/, current). Moving the
// whole apps/<id> directory would make RemoveAll hit root-owned releases and
// break every upload after the first deploy.
func replaceSourceEntries(target, src string) error {
	if err := os.MkdirAll(target, 0o711); err != nil {
		return err
	}
	reserved := map[string]bool{
		"releases": true, "shared": true, "source": true, "current": true,
		".upload-old": true,
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if reserved[entry.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(target, entry.Name())); err != nil {
			return err
		}
	}
	srcEntries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range srcEntries {
		if reserved[entry.Name()] {
			return fmt.Errorf("reserved source name: %s", entry.Name())
		}
		if err := os.Rename(filepath.Join(src, entry.Name()), filepath.Join(target, entry.Name())); err != nil {
			return err
		}
	}
	return os.RemoveAll(src)
}

// writeToTemp streams an upload to a temporary file in workDir.
func writeToTemp(path string, body io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, body)
	return err
}

// extractArchive detects tar.gz or zip by filename suffix and extracts to
// dest. Other formats are rejected.
func extractArchive(archivePath, filename, dest string) error {
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return untarGz(archivePath, dest)
	case strings.HasSuffix(lower, ".zip"):
		return unzip(archivePath, dest)
	default:
		return fmt.Errorf("unsupported archive format: %s", filename)
	}
}

func untarGz(archivePath, dest string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip reader: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	entries := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeDir {
			continue
		}
		entries++
		if entries > MaxArchiveEntries {
			return fmt.Errorf("archive has too many entries")
		}
		if hdr.Size < 0 || total+hdr.Size > MaxExtractedBytes {
			return fmt.Errorf("archive expands beyond %d bytes", int64(MaxExtractedBytes))
		}
		total += hdr.Size
		// Path-traversal guard: reject absolute paths and `..` segments
		// regardless of how they would resolve.
		if filepath.IsAbs(hdr.Name) || strings.HasPrefix(hdr.Name, "/") {
			return fmt.Errorf("illegal path in archive: %s", hdr.Name)
		}
		target := filepath.Join(dest, hdr.Name)
		rel, err := filepath.Rel(dest, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("illegal path in archive: %s", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			_ = out.Close()
			return err
		}
		_ = out.Close()
	}
}

// unzip is a minimal ZIP extractor that handles deflate-stored entries.
func unzip(archivePath, dest string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer r.Close()
	var total uint64
	if len(r.File) > MaxArchiveEntries {
		return fmt.Errorf("archive has too many entries")
	}
	for _, f := range r.File {
		if filepath.IsAbs(f.Name) || strings.HasPrefix(f.Name, "/") {
			return fmt.Errorf("illegal path in archive: %s", f.Name)
		}
		target := filepath.Join(dest, f.Name)
		rel, err := filepath.Rel(dest, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("illegal path in archive: %s", f.Name)
		}
		if total+f.UncompressedSize64 > MaxExtractedBytes {
			return fmt.Errorf("archive expands beyond %d bytes", int64(MaxExtractedBytes))
		}
		total += f.UncompressedSize64
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		zr, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			_ = zr.Close()
			return err
		}
		if _, err := io.Copy(out, zr); err != nil {
			_ = zr.Close()
			_ = out.Close()
			return err
		}
		_ = zr.Close()
		_ = out.Close()
	}
	return nil
}

// DeleteEnvVar removes a single env var by key.
func (s *Service) DeleteEnvVar(userID, appID, key string) error {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return ErrNotFound
	}
	if err := s.repo.DeleteEnvVar(appID, key); err != nil {
		return err
	}
	s.recordAudit(context.Background(), userID, "app.env.delete", "app", appID, map[string]any{"key": key})
	return nil
}
func (s *Service) SetEnvVars(userID, appID string, vars []EnvVarInput) error {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return ErrNotFound
	}
	for _, v := range vars {
		encrypted, err := s.enc.Encrypt([]byte(v.Value))
		if err != nil {
			return fmt.Errorf("app: encrypt env var: %w", err)
		}
		if err := s.repo.UpsertEnvVar(appID, v.Key, encrypted); err != nil {
			return err
		}
	}
	s.recordAudit(context.Background(), userID, "app.env.update", "app", appID, map[string]any{"keys": envKeys(vars)})
	return nil
}

// GetEnvVarKeys returns the list of env var keys (without values).
func (s *Service) GetEnvVarKeys(userID, appID string) ([]domain.AppEnvVar, error) {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return nil, ErrNotFound
	}
	return s.repo.ListEnvVars(appID)
}

// Logs returns the last n lines of the process log file. An app that has never
// started simply has no file, which is an empty list rather than an error.
func (s *Service) Logs(userID, appID string, lines int) ([]string, error) {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return nil, ErrNotFound
	}
	if lines <= 0 || lines > 1000 {
		lines = 200
	}

	path := filepath.Join(s.dataDir, "logs", appID, "output.log")
	isi, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("app: read logs: %w", err)
	}

	semua := strings.Split(strings.TrimRight(string(isi), "\n"), "\n")
	if len(semua) > lines {
		semua = semua[len(semua)-lines:]
	}
	if len(semua) == 1 && semua[0] == "" {
		return []string{}, nil
	}
	return semua, nil
}

// ListDeployments returns deployments for an app.
func (s *Service) ListDeployments(userID, appID string) ([]domain.AppDeployment, error) {
	if _, err := s.repo.FindByIDForUser(userID, appID); err != nil {
		return nil, ErrNotFound
	}
	return s.repo.ListDeployments(appID)
}

func envKeys(vars []EnvVarInput) []string {
	keys := make([]string, 0, len(vars))
	for _, v := range vars {
		if v.Key != "" {
			keys = append(keys, v.Key)
		}
	}
	return keys
}
