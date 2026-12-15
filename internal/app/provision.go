package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/razad/razad/internal/domain"
	processpkg "github.com/razad/razad/internal/process"
	runtimepkg "github.com/razad/razad/internal/runtime"
)

// DeployCheck is what the assistant and the panel can inspect before deploying.
type DeployCheck struct {
	Runtime        string   `json:"runtime"`
	StartCommand   string   `json:"start_command"`
	BuildCommands  []string `json:"build_commands"`
	MissingTools   []string `json:"missing_tools"`
	InstallProfile string   `json:"install_profile,omitempty"`
	AutoDownload   []string `json:"auto_download"`
	HasEnvExample  bool     `json:"has_env_example"`
	PhpConstraint  string   `json:"php_constraint,omitempty"`
	Notes          []string `json:"notes,omitempty"`
}

// CheckDeploy clones the app's repository into a scratch directory and reports
// what the deploy needs. The clone is removed afterwards; the running app is
// untouched.
func (s *Service) CheckDeploy(ctx context.Context, userID, appID string) (*DeployCheck, error) {
	app, err := s.repo.FindByIDForUser(userID, appID)
	if err != nil {
		return nil, ErrNotFound
	}
	tmp := filepath.Join(s.dataDir, "tmp", "check-"+appID)
	defer os.RemoveAll(tmp)
	if err := s.fetchSource(ctx, app.GitURL, tmp, s.mayUseGitToken(userID)); err != nil {
		return nil, err
	}
	project, err := runtimepkg.Analyze(tmp)
	if err != nil {
		return nil, err
	}
	start := app.StartCmd
	if start == "" {
		start = project.StartCommand
	}
	check := &DeployCheck{
		Runtime:       app.Runtime,
		StartCommand:  start,
		BuildCommands: project.BuildCommands,
		HasEnvExample: project.HasEnvExample,
		PhpConstraint: project.PhpConstraint,
	}
	if project.HasArtisan {
		check.Notes = append(check.Notes, "Laravel: Razad generates .env with APP_KEY, uses SQLite outside the workdir, and runs migrations after composer install.")
	}
	if project.HasPackageJSON {
		if _, err := exec.LookPath("node"); err != nil {
			check.AutoDownload = append(check.AutoDownload, "Node.js 20 with npm (downloaded into the Razad data directory)")
		}
	}
	if project.HasComposer {
		profile := phpProfile(project.PhpConstraint)
		if _, err := exec.LookPath("php"); err != nil {
			check.MissingTools = append(check.MissingTools, "php")
			check.InstallProfile = profile
			check.Notes = append(check.Notes, "PHP cannot be downloaded without root; install it from Settings → System dependencies (root password is used once and not stored).")
		} else if profile == "php80" && !binaryExists("/usr/bin/php8.0") {
			check.MissingTools = append(check.MissingTools, "php8.0")
			check.InstallProfile = profile
			check.Notes = append(check.Notes, "This lock file needs PHP 8.0; the host has a newer PHP. Install PHP 8.0 from Settings → System dependencies.")
		} else {
			check.AutoDownload = append(check.AutoDownload, "composer.phar (downloaded into the Razad data directory)")
		}
	}
	return check, nil
}

func binaryExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func phpForProject(constraint string) string {
	if phpProfile(constraint) == "php80" && binaryExists("/usr/bin/php8.0") {
		return "/usr/bin/php8.0"
	}
	if php, err := exec.LookPath("php"); err == nil {
		return php
	}
	return "php"
}

func phpProfile(constraint string) string {
	c := strings.ReplaceAll(constraint, " ", "")
	if strings.Contains(c, "^8.0") || strings.Contains(c, "<8.1") || strings.Contains(c, "<8.2") {
		return "php80"
	}
	return "php"
}

// prepareProject resolves the build and start commands and provisions the
// per-data-directory toolchain. It returns environment variables that must be
// added to both the build and the app process (currently PATH).
func (s *Service) prepareProject(ctx context.Context, appID, workDir string, app *domain.App) (build, start string, extra map[string]string, project runtimepkg.Project, err error) {
	project, err = runtimepkg.Analyze(workDir)
	if err != nil {
		return "", "", nil, project, err
	}
	detected, err := runtimepkg.New().Detect(workDir, app.Runtime)
	if err != nil {
		return "", "", nil, project, err
	}
	start = app.StartCmd
	if start == "" {
		start = project.StartCommand
	}
	if start == "" {
		start = detected.StartCommand
	}
	start = normalizeStartCommand(start)
	build = strings.Join(project.BuildCommands, " && ")
	extra = map[string]string{}

	if project.HasPackageJSON {
		nodeBin, nodeErr := s.ensureNode(ctx)
		if nodeErr != nil {
			return "", "", nil, project, nodeErr
		}
		if nodeBin != "" {
			extra["PATH"] = nodeBin + string(os.PathListSeparator) + os.Getenv("PATH")
		}
	}
	if project.HasComposer {
		php, lookErr := exec.LookPath("php")
		if lookErr != nil {
			return "", "", nil, project, fmt.Errorf("this repository needs PHP, but php is not installed on the host")
		}
		if phpProfile(project.PhpConstraint) == "php80" && binaryExists("/usr/bin/php8.0") {
			php = "/usr/bin/php8.0"
			start = strings.Replace(start, "php artisan", php+" artisan", 1)
		}
		composer := ""
		if s.tools != nil {
			composer, err = s.tools.EnsureComposer(ctx)
			if err != nil {
				return "", "", nil, project, fmt.Errorf("download composer: %w", err)
			}
		}
		if composer != "" {
			build = strings.Replace(build, "composer install", php+" "+composer+" install", 1)
		}
	}
	return build, start, extra, project, nil
}

// ensureNode prefers an adequate host Node.js and otherwise downloads one.
func (s *Service) ensureNode(ctx context.Context) (string, error) {
	nodePath, nodeErr := exec.LookPath("node")
	_, npmErr := exec.LookPath("npm")
	if nodeErr == nil && npmErr == nil {
		if major := nodeMajor(nodePath); major == 0 || major >= 18 {
			return "", nil
		}
	}
	if s.tools == nil {
		return "", fmt.Errorf("node and npm are required; install Node.js 18+ on the host")
	}
	bin, err := s.tools.EnsureNode(ctx)
	if err != nil {
		return "", fmt.Errorf("download node: %w", err)
	}
	return bin, nil
}

func nodeMajor(path string) int {
	out, err := exec.Command(path, "--version").Output()
	if err != nil {
		return 0
	}
	v := strings.TrimSpace(string(out))
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '.'); i > 0 {
		v = v[:i]
	}
	n, _ := strconv.Atoi(v)
	return n
}

// bootstrapLaravel creates a stable .env in the data directory, copies it into
// the deploy workdir, ensures APP_KEY, and points SQLite outside the workdir.
func (s *Service) bootstrapLaravel(appID string, appPort int, baseURL string, workDir string) (map[string]string, error) {
	envDir := filepath.Join(s.dataDir, "appenv")
	if err := os.MkdirAll(envDir, 0o700); err != nil {
		return nil, err
	}
	persistent := filepath.Join(envDir, appID+".env")
	target := filepath.Join(workDir, ".env")

	content := ""
	if raw, err := os.ReadFile(target); err == nil {
		content = string(raw)
	} else if raw, err := os.ReadFile(persistent); err == nil {
		content = string(raw)
	} else if raw, err := os.ReadFile(filepath.Join(workDir, ".env.example")); err == nil {
		content = string(raw)
	}

	key := envValue(content, "APP_KEY")
	if key == "" {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		key = "base64:" + base64.StdEncoding.EncodeToString(buf)
	}
	dataDir := filepath.Join(s.dataDir, "appdata")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, appID+".sqlite")
	if f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		f.Close()
	}
	values := map[string]string{
		"APP_NAME":         "Laravel",
		"APP_ENV":          "production",
		"APP_DEBUG":        "false",
		"APP_KEY":          key,
		"APP_URL":          appURL(appPort, baseURL),
		"LOG_CHANNEL":      "stderr",
		"DB_CONNECTION":    "sqlite",
		"DB_DATABASE":      dbPath,
		"SESSION_DRIVER":   "file",
		"CACHE_DRIVER":     "file",
		"QUEUE_CONNECTION": "sync",
	}
	for k, v := range values {
		content = setEnvLine(content, k, v)
	}
	if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(persistent, []byte(content), 0o600); err != nil {
		return nil, err
	}
	env := make(map[string]string, len(values))
	for k, v := range values {
		env[k] = v
	}
	return env, nil
}

func envValue(content, key string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, key+"=") {
			return strings.Trim(strings.TrimPrefix(line, key+"="), `"'`)
		}
	}
	return ""
}

func setEnvLine(content, key, value string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), key+"=") {
			lines[i] = key + "=" + value
			return strings.Join(lines, "\n")
		}
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content + key + "=" + value + "\n"
}

func (s *Service) migrateLaravelFor(ctx context.Context, appID, workDir, php string, env map[string]string) (string, error) {
	if iso, ok := s.proc.(isolatedRunner); ok && appID != "" {
		if php == "" {
			var err error
			php, err = exec.LookPath("php")
			if err != nil {
				return "", err
			}
		}
		command := "'" + strings.ReplaceAll(php, "'", "'\\''") + "' artisan migrate --force --no-interaction"
		out, err := iso.RunIsolated(ctx, appID, command, flattenEnv(env))
		return s.redactOutput(out), err
	}
	return s.migrateLaravel(ctx, workDir, php, env)
}

// migrateLaravel runs pending migrations against the app's SQLite database.
func (s *Service) migrateLaravel(ctx context.Context, workDir, php string, env map[string]string) (string, error) {
	if php == "" {
		var err error
		php, err = exec.LookPath("php")
		if err != nil {
			return "", err
		}
	}
	cmd := exec.CommandContext(ctx, php, "artisan", "migrate", "--force", "--no-interaction")
	cmd.Dir = workDir
	cmd.Env = processpkg.EnvironmentForApp(workDir, flattenEnv(env))
	out, err := cmd.CombinedOutput()
	return s.redactOutput(string(out)), err
}

func appURL(port int, baseURL string) string {
	if strings.TrimSpace(baseURL) != "" {
		return strings.TrimRight(baseURL, "/")
	}
	if port <= 0 {
		port = 8000
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

func normalizeStartCommand(start string) string {
	switch start {
	case "php artisan serve", "php artisan serve --host=0.0.0.0 --port=8000":
		return "php artisan serve --host=127.0.0.1 --port=${PORT:-8000}"
	case "npm run dev -- --host 0.0.0.0 --port=3000":
		return ""
	}
	return start
}
