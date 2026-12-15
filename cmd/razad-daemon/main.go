package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/razad/razad/internal/ai"
	"github.com/razad/razad/internal/api"
	"github.com/razad/razad/internal/app"
	"github.com/razad/razad/internal/appcenter"
	"github.com/razad/razad/internal/appctl"
	"github.com/razad/razad/internal/audit"
	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/backup"
	"github.com/razad/razad/internal/config"
	"github.com/razad/razad/internal/crypto"
	"github.com/razad/razad/internal/database"
	"github.com/razad/razad/internal/deployments"
	"github.com/razad/razad/internal/disk"
	"github.com/razad/razad/internal/domains"
	"github.com/razad/razad/internal/events"
	"github.com/razad/razad/internal/install"
	"github.com/razad/razad/internal/job"
	"github.com/razad/razad/internal/metrics"
	"github.com/razad/razad/internal/notification"
	"github.com/razad/razad/internal/observability"
	"github.com/razad/razad/internal/org"
	"github.com/razad/razad/internal/policies"
	"github.com/razad/razad/internal/process"
	"github.com/razad/razad/internal/projects"
	"github.com/razad/razad/internal/proxy"
	"github.com/razad/razad/internal/secureproc"
	"github.com/razad/razad/internal/server"
	"github.com/razad/razad/internal/services"
	"github.com/razad/razad/internal/settings"
	"github.com/razad/razad/internal/ssl"
	"github.com/razad/razad/internal/systemdeps"
	"github.com/razad/razad/internal/toolchain"
	"github.com/razad/razad/internal/update"
	websocketpkg "github.com/razad/razad/internal/websocket"
	"github.com/razad/razad/web"
)

// Version is injected at build time with -ldflags "-X main.Version=…"; the
// default keeps a plain `go build` honest about being an untagged build.
var Version = "dev"

func main() {
	// CLI sub-commands. The daemon is normally started with no args; flags
	// here are used by the installer (`-install`) and operators (`-migrate`).
	versionFlag := flag.Bool("version", false, "print the build version and exit")
	installFlag := flag.Bool("install", false, "materialize systemd unit + config and exit")
	migrateFlag := flag.Bool("migrate", false, "run pending migrations and exit")
	migrateDownFlag := flag.Int("migrate-down", 0, "rollback N migrations and exit")
	migrateStatusFlag := flag.Bool("migrate-status", false, "print migration status and exit")
	restoreFile := flag.String("restore", "", "restore the database or data dir from an archive and exit (stop the daemon first)")
	updateFlag := flag.Bool("update", false, "install the latest release and restart the service (root)")
	updateVersion := flag.String("update-version", "", "release tag to install with -update (default: latest)")
	updateNoRestart := flag.Bool("update-no-restart", false, "with -update, do not restart the service")

	installDataDir := flag.String("data-dir", "", "data directory (install)")
	installConfig := flag.String("config", "", "config file path (install)")
	installHost := flag.String("host", "", "listen host (install)")
	installPort := flag.Int("port", 0, "listen port (install)")
	installService := flag.String("service-name", "", "systemd service name (install)")
	installUser := flag.String("user", "", "system user (install)")
	installGroup := flag.String("group", "", "system group (install)")

	flag.Parse()
	if err := secureproc.NonDumpable(); err != nil {
		slog.Warn("cannot disable process dumpability", "error", err)
	}

	if *versionFlag {
		fmt.Println("razad-daemon", Version)
		return
	}
	if *updateFlag {
		runUpdateCLI(*updateVersion, *updateNoRestart)
		return
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}
	startedAt := time.Now()

	if *installFlag {
		runInstall(cfg, installOpts{
			DataDir: *installDataDir, Config: *installConfig,
			Host: *installHost, Port: *installPort,
			ServiceName: *installService, User: *installUser, Group: *installGroup,
		})
		return
	}

	if *restoreFile != "" {
		runRestoreCLI(cfg, *restoreFile)
		return
	}

	if *migrateFlag || *migrateDownFlag > 0 || *migrateStatusFlag {
		runMigrateCLI(cfg, *migrateFlag, *migrateDownFlag, *migrateStatusFlag)
		return
	}

	logLevel := slog.LevelInfo
	if cfg.Debug {
		logLevel = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: logLevel,
	})))

	slog.Info("starting razad daemon", "build", Version, "version", cfg.Version, "mode", cfg.Mode)

	db, err := database.Open(cfg.Database)
	if err != nil {
		slog.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if cfg.AutoMigrate {
		if err := database.Migrate(db); err != nil {
			slog.Error("failed to run migrations", "error", err)
			os.Exit(1)
		}
	}

	// --- Audit ---
	auditSvc := audit.NewService(db)
	policySvc := policies.NewService(policies.NewRepository(db))
	auditHandler := audit.NewHandler(auditSvc)

	// --- Auth ---
	authRepo := auth.NewRepository(db)
	authSvc := auth.NewService(authRepo, cfg.Auth.SessionTTLMinutes)
	authHandler := auth.NewHandler(authSvc)
	authHandler.SetLimiter(auth.NewFileLimiter(filepath.Join(cfg.DataDir, "login-throttle.json"), auth.DefaultMaxAttempts, auth.DefaultWindow))
	authHandler.SetIPLimiter(auth.NewFileLimiter(filepath.Join(cfg.DataDir, "login-throttle-ip.json"), 30, auth.DefaultWindow))
	authHandler.SetRegistrationLimiter(auth.NewFileLimiter(filepath.Join(cfg.DataDir, "registration-throttle.json"), 5, time.Hour))
	authHandler.SetInviteToken(os.Getenv("RAZAD_REGISTRATION_TOKEN"))
	registrationMode := auth.RegistrationMode(os.Getenv("RAZAD_REGISTRATION"))
	authHandler.SetRegistrationOpen(registrationMode != "closed")
	authHandler.SetRegistrationApproval(registrationMode == "approval")
	authMiddleware := auth.Middleware(authSvc)

	// --- Org ---
	orgRepo := org.NewRepository(db)
	orgSvc := org.NewService(orgRepo)
	orgSvc.SetAuditor(auditSvc)
	orgHandler := org.NewHandler(orgSvc)

	// --- Projects ---
	projectRepo := projects.NewRepository(db)
	projectSvc := projects.NewService(projectRepo)
	projectSvc.SetAuditor(auditSvc)
	projectHandler := projects.NewHandler(projectSvc)

	// --- Crypto ---
	secret, err := config.EnsureSecretKey(cfg.DataDir, cfg.Auth.SecretKey)
	if err != nil {
		slog.Error("failed to prepare the secret key", "error", err)
		os.Exit(1)
	}
	enc, err := crypto.New(secret)
	if err != nil {
		slog.Error("failed to initialize crypto", "error", err)
		os.Exit(1)
	}

	// --- Process Runner ---
	procRunnerCfg := process.Config{
		DataDir: cfg.DataDir,
	}
	if v := os.Getenv("RAZAD_PROCESS_RUNNER"); v == "systemd" || v == "privileged" {
		procRunnerCfg.Runner = v
	}
	procRunnerCfg.Socket = os.Getenv("RAZAD_APPCTL_SOCKET")
	procRunner := process.New(procRunnerCfg)
	runnerName := procRunnerCfg.Runner
	if runnerName == "" {
		if procRunnerCfg.Socket != "" {
			runnerName = "privileged"
		} else {
			runnerName = "local"
		}
	}

	settingsHandler := settings.NewHandler(authSvc, orgRepo, settings.Info{
		Version:           Version,
		Mode:              cfg.Mode,
		Port:              cfg.Port,
		DataDir:           cfg.DataDir,
		DBPath:            cfg.Database.DSN,
		Runner:            runnerName,
		SessionTTLMinutes: cfg.Auth.SessionTTLMinutes,
		DiskWarnPercent:   cfg.Disk.WarnPercent,
		DiskCritPercent:   cfg.Disk.CritPercent,
		StartedAt:         startedAt,
	})

	// --- Health Collector ---
	healthCollector := server.NewCollector(cfg.DataDir)

	_ = os.Chmod(cfg.DataDir, 0o711)
	_ = os.MkdirAll(filepath.Join(cfg.DataDir, "logs"), 0o700)
	_ = os.Chmod(filepath.Join(cfg.DataDir, "logs"), 0o700)

	// --- WebSocket Hub ---
	wsHub := websocketpkg.NewHub(cfg.AllowedOrigins...)
	logStreamer := observability.NewLogStreamer(wsHub, cfg.DataDir)

	// --- App ---
	appRepo := app.NewRepository(db)
	appSvc := app.NewService(appRepo, procRunner, enc, cfg.DataDir)
	appSvc.Reconcile(context.Background())
	appSvc.SetGitToken(cfg.GitToken)
	appSvc.SetOperatorCheck(func(userID string) bool {
		u, err := authRepo.FindByID(userID)
		return err == nil && u.IsOperator
	})
	appSvc.SetToolchain(toolchain.New(filepath.Join(cfg.DataDir, "toolchains")))
	appSvc.SetAuditor(auditSvc)
	wsHub.SetAuthorization(authSvc, appRepo)
	appSvc.SetPolicyGuard(policySvc)
	appSvc.SetLogStreamer(logStreamer)
	appHandler := app.NewHandler(appSvc)
	metricsSvc := metrics.New(procRunner)
	metricsHandler := metrics.NewHandler(metricsSvc, appSvc)

	// --- Database ---
	dbRepo := database.NewRepository(db)
	dbRunner := procRunner
	if procRunnerCfg.Socket != "" {
		dbRunner = process.NewPrivilegedService(procRunnerCfg.Socket)
	}
	dbSvc := database.NewService(dbRepo, dbRunner, cfg.DataDir)
	_ = dbSvc.HardenPermissions()
	dbSvc.SetEncrypter(enc)
	dbSvc.SetAuditor(auditSvc)
	dbHandler := database.NewHandler(dbSvc)

	// --- App Center ---
	var appcenterInstaller appcenter.Installer
	if socket := os.Getenv("RAZAD_APPCTL_SOCKET"); socket != "" {
		appcenterInstaller = appctl.NewClient(socket)
	}
	appcenterSvc := appcenter.NewService(appcenterInstaller)
	appcenterSvc.SetAuditor(auditSvc)
	appcenterHandler := appcenter.NewHandler(appcenterSvc)

	// --- Proxy ---
	proxyBase := filepath.Join(cfg.DataDir, "nginx")
	if socket := os.Getenv("RAZAD_APPCTL_SOCKET"); socket != "" {
		proxyBase = "/etc/nginx"
	}
	proxySvc := proxy.NewService(proxyBase)
	proxySvc.SetForbiddenPorts(cfg.Port)
	if socket := os.Getenv("RAZAD_APPCTL_SOCKET"); socket != "" {
		proxySvc.SetHelper(appctl.NewClient(socket))
	}
	proxyHandler := proxy.NewHandler(proxySvc, auditSvc)

	// --- SSL ---
	sslSvc := ssl.NewService(filepath.Join(cfg.DataDir, "letsencrypt"))
	backupSvc := backup.NewService(db, cfg.DataDir)
	sslSvc.SetRepository(ssl.NewRepository(db))
	sslSvc.SetAuditor(auditSvc)
	sslHandler := ssl.NewHandler(sslSvc)

	// --- Domains ---
	domainRepo := domains.NewRepository(db)
	domainSvc := domains.NewService(domainRepo)
	domainSvc.SetAuditor(auditSvc)
	domainSvc.SetAppChecker(appRepo)
	domainHandler := domains.NewHandler(domainSvc)
	proxyHandler.SetDomainLookup(domainRepo)
	sslHandler.SetDomainVerifier(domainRepo)

	// --- Deployments ---
	deploymentSvc := deployments.NewService(deployments.NewAppAdapter(appRepo, appSvc))
	deploymentSvc.SetAuditor(auditSvc)
	deploymentHandler := deployments.NewHandler(deploymentSvc)
	deploymentHandler.SetPolicies(policySvc)

	// --- Jobs ---
	jobRepo := job.NewRepository(db)
	jobSvc := job.NewService(jobRepo)

	// --- AI ---
	aiSvc := ai.NewService(ai.NewRepository(db), enc, appSvc, jobSvc, auditSvc)
	aiSvc.SetWorkspace(projectSvc, dbSvc, domainSvc, sslSvc, backupSvc)
	aiHandler := ai.NewHandler(aiSvc)
	aiHandler.SetOrgAdminCheck(func(orgID, userID string) (bool, error) {
		// A brand-new user has no project/app yet, so EnsurePersonal has not
		// created the membership row. Their personal org is still theirs.
		if orgID == "org-"+userID {
			return true, nil
		}
		m, err := orgRepo.FindMember(orgID, userID)
		if err != nil {
			if errors.Is(err, org.ErrNotFound) {
				return false, nil
			}
			return false, err
		}
		return m.Role == "admin" || m.Role == "owner", nil
	})

	notifSvc := notification.NewService(notification.NewRepository(db), enc)
	diskSvc := disk.NewService(cfg.DataDir, cfg.Disk.WarnPercent, cfg.Disk.CritPercent)
	appSvc.SetDeployFailureHook(func(appID, appName, deploymentID, pesan string) {
		notifSvc.NotifyDeployFailed(appName, appID, deploymentID, pesan)
	})
	// Run failures go out to every subscribed channel without blocking the tick.
	jobSvc.SetFailureHook(func(j job.Job, err error) {
		notifSvc.NotifyJobFailed(j.Name, j.Kind, err.Error())
	})
	if err := jobSvc.Register("log_retention", job.RetentionHandler(filepath.Join(cfg.DataDir, "logs"), 14*24*time.Hour)); err != nil {
		slog.Error("register job handler", "kind", "log_retention", "error", err)
		os.Exit(1)
	}
	if err := jobSvc.Register("certificate_check", job.CertificateCheckHandler(func() ([]job.CertExpiry, error) {
		certs, err := sslSvc.ListAll()
		if err != nil {
			return nil, err
		}
		out := make([]job.CertExpiry, 0, len(certs))
		for _, c := range certs {
			out = append(out, job.CertExpiry{
				CommonName: c.CommonName,
				Status:     c.Status,
				ExpiresAt:  c.ExpiresAt,
			})
		}
		return out, nil
	}, 30*24*time.Hour)); err != nil {
		slog.Error("register job handler", "kind", "certificate_check", "error", err)
		os.Exit(1)
	}
	if err := jobSvc.Register("backup", func(ctx context.Context) (string, error) {
		b, err := backupSvc.Create(ctx, backup.KindDatabase)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("backup database %s (%d KB)", b.Filename, b.SizeBytes/1024), nil
	}); err != nil {
		slog.Error("register job handler", "kind", "backup", "error", err)
		os.Exit(1)
	}
	var levelDiskTerakhir string
	var levelDiskMu sync.Mutex
	if err := jobSvc.Register("disk_check", func(ctx context.Context) (string, error) {
		u, err := diskSvc.Usage()
		if err != nil {
			return "", err
		}
		levelDiskMu.Lock()
		berubah := levelDiskTerakhir != u.Level
		levelDiskTerakhir = u.Level
		levelDiskMu.Unlock()

		// Satu peringatan per transisi level: berganti jam tiap jam saat disk
		// masih penuh akan jadi spam.
		if berubah && u.Level != disk.LevelOK {
			notifSvc.NotifyDiskWarning(u.Level, u.Percent, u.WarnPercent, u.CritPercent, u.FreeBytes, u.TotalBytes)
		}
		return fmt.Sprintf("disk %.1f%% terpakai (level %s), sisa %s dari %s",
			u.Percent, u.Level, disk.FormatBytes(u.FreeBytes), disk.FormatBytes(u.TotalBytes)), nil
	}); err != nil {
		slog.Error("register job handler", "kind", "disk_check", "error", err)
		os.Exit(1)
	}

	backupHandler := backup.NewHandler(backupSvc)
	notifHandler := notification.NewHandler(notifSvc)

	eventsHandler := events.NewHandler(auditSvc, appRepo, jobSvc)
	servicesHandler := services.NewHandler(jobSvc, wsHub, logStreamer, notifSvc, services.Info{
		Version:     Version,
		Mode:        cfg.Mode,
		Runner:      runnerName,
		TickSeconds: int(job.TickInterval.Seconds()),
		StartedAt:   startedAt,
	})
	policiesHandler := policies.NewHandler(policySvc, policies.Info{
		DiskWarnPercent:   cfg.Disk.WarnPercent,
		DiskCritPercent:   cfg.Disk.CritPercent,
		SessionTTLMinutes: cfg.Auth.SessionTTLMinutes,
		AllowedOrigins:    cfg.AllowedOrigins,
		AutoMigrate:       cfg.AutoMigrate,
		Runner:            runnerName,
	})
	policiesHandler.SetAuditor(auditSvc)
	diskHandler := disk.NewHandler(diskSvc)
	jobHandler := job.NewHandler(jobSvc)
	// Defaults are created once; a fresh install gets both without setup.
	for _, bawaan := range []struct {
		nama  string
		kind  string
		detik int
	}{
		{"Retensi log", "log_retention", 24 * 3600},
		{"Pemeriksaan sertifikat", "certificate_check", 24 * 3600},
		{"Backup database", "backup", 24 * 3600},
		{"Cek kapasitas disk", "disk_check", 3600},
	} {
		if _, err := jobSvc.EnsureDefault(bawaan.nama, bawaan.kind, bawaan.detik); err != nil {
			slog.Warn("default job not created", "kind", bawaan.kind, "error", err)
		}
	}

	// --- Seed admin ---
	seedAdminIfNeeded(authSvc, cfg.DataDir)
	grantOperators(authSvc, os.Getenv("RAZAD_OPERATOR_EMAILS"))

	// --- Router ---
	router := api.NewRouter()

	router.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	router.HandleFunc("/api/v1/auth/login", authHandler.Login)
	router.HandleFunc("/api/v1/auth/logout", authHandler.Logout)
	router.HandleFunc("/api/v1/auth/register", authHandler.Register)

	// Authenticate first, then resolve the active organization: project and
	// domain handlers scope every query by requestctx.OrgID.
	protected := router.Group(func(next http.Handler) http.Handler {
		return authMiddleware(org.Middleware(orgRepo)(next))
	})
	protected.HandleFunc("/api/v1/health/stats", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, http.StatusOK, healthCollector.Collect())
	})
	protected.HandleFunc("/ws", wsHub.HandleConnection)
	protected.HandleFunc("/api/v1/auth/me", authHandler.Me)
	protected.HandleFunc("/api/v1/admin/users", authHandler.PendingUsers)
	protected.HandleFunc("/api/v1/admin/users/", authHandler.ReviewUser)
	protected.HandleFunc("/api/v1/settings/profile", settingsHandler.Profile)
	protected.HandleFunc("/api/v1/settings/password", settingsHandler.Password)
	protected.HandleFunc("/api/v1/settings/sessions", settingsHandler.Sessions)
	protected.HandleFunc("/api/v1/settings/sessions/", settingsHandler.Session)
	protected.HandleFunc("/api/v1/system/info", settingsHandler.System)
	updateChecker := update.NewChecker(os.Getenv("RAZAD_UPDATE_REPO"))
	updateHandler := &update.Handler{
		Version:       Version,
		Checker:       updateChecker,
		InstalledPath: "/usr/local/bin/razad-daemon",
		RunUpdate:     runPanelUpdate,
	}
	protected.HandleFunc("/api/v1/system/update", updateHandler.ServeHTTP)
	protected.HandleFunc("/api/v1/system/services", servicesHandler.List)
	protected.HandleFunc("/api/v1/events", eventsHandler.List)
	protected.HandleFunc("/api/v1/policies", policiesHandler.List)
	protected.HandleFunc("/api/v1/policies/", policiesHandler.Item)
	protected.Handle("/api/v1/orgs", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			orgHandler.List(w, r)
		case http.MethodPost:
			orgHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	protected.HandleFunc("/api/v1/orgs/", orgHandler.Members)

	// --- Project Routes (full CRUD on /api/v1/projects) ---
	protected.HandleFunc("/api/v1/projects", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			projectHandler.List(w, r)
		case http.MethodPost:
			projectHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	})

	// --- App Routes ---
	protected.Handle("/api/v1/apps", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			appHandler.ListAll(w, r)
		case http.MethodPost:
			appHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	protected.Handle("/api/v1/apps/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Route based on path suffix
		path := r.URL.Path

		switch {
		case hasSuffix(path, "/deployments") && r.Method == http.MethodGet:
			appHandler.Deployments(w, r)
		case hasSuffix(path, "/deploy") && r.Method == http.MethodPost:
			appHandler.Deploy(w, r)
		case hasSuffix(path, "/stop") && r.Method == http.MethodPost:
			appHandler.Stop(w, r)
		case hasSuffix(path, "/restart") && r.Method == http.MethodPost:
			appHandler.Restart(w, r)
		case hasSuffix(path, "/upload") && r.Method == http.MethodPost:
			appHandler.Upload(w, r)
		case hasSuffix(path, "/redeploy") && r.Method == http.MethodPost:
			deploymentHandler.Redeploy(w, r)
		case strings.Count(path, "/") >= 5 && isEnvKeyPath(path) && r.Method == http.MethodDelete:
			appHandler.EnvKey(w, r)
		case hasSuffix(path, "/logs") && r.Method == http.MethodGet:
			appHandler.Logs(w, r)
		case hasSuffix(path, "/metrics") && r.Method == http.MethodGet:
			metricsHandler.App(w, r)
		case hasSuffix(path, "/env"):
			appHandler.Env(w, r)
		case r.Method == http.MethodGet:
			appHandler.Get(w, r)
		case r.Method == http.MethodPatch:
			appHandler.Update(w, r)
		case r.Method == http.MethodDelete:
			appHandler.Delete(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	protected.Handle("/api/v1/projects/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hasSuffix(r.URL.Path, "/apps") && r.Method == http.MethodGet {
			appHandler.List(w, r)
		} else if r.Method == http.MethodGet {
			projectHandler.Get(w, r)
		} else if r.Method == http.MethodPatch {
			projectHandler.Update(w, r)
		} else if r.Method == http.MethodDelete {
			projectHandler.Delete(w, r)
		} else {
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	protected.Handle("/api/v1/databases", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			dbHandler.List(w, r)
		case http.MethodPost:
			dbHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	protected.Handle("/api/v1/databases/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case hasSuffix(path, "/deploy") && r.Method == http.MethodPost:
			dbHandler.Deploy(w, r)
		case hasSuffix(path, "/stop") && r.Method == http.MethodPost:
			dbHandler.Stop(w, r)
		case hasSuffix(path, "/restart") && r.Method == http.MethodPost:
			dbHandler.Restart(w, r)
		case hasSuffix(path, "/status") && r.Method == http.MethodGet:
			dbHandler.Status(w, r)
		case hasSuffix(path, "/credentials") && r.Method == http.MethodGet:
			dbHandler.Credentials(w, r)
		case r.Method == http.MethodGet:
			dbHandler.Get(w, r)
		case r.Method == http.MethodDelete:
			dbHandler.Delete(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	protected.HandleFunc("/api/v1/ai", aiHandler.Index)
	protected.HandleFunc("/api/v1/ai/settings", aiHandler.Settings)
	protected.HandleFunc("/api/v1/ai/test", aiHandler.Test)
	protected.HandleFunc("/api/v1/ai/chat", aiHandler.Chat)
	protected.HandleFunc("/api/v1/ai/chat/stream", aiHandler.ChatStream)
	protected.HandleFunc("/api/v1/ai/history", aiHandler.History)
	protected.HandleFunc("/api/v1/ai/actions/", aiHandler.Action)

	protected.HandleFunc("/api/v1/proxy/render", proxyHandler.Render)
	protected.HandleFunc("/api/v1/proxy/apply", proxyHandler.Apply)
	protected.HandleFunc("/api/v1/proxy/rollback", proxyHandler.Rollback)
	protected.HandleFunc("/api/v1/ssl/issue", sslHandler.Issue)
	protected.HandleFunc("/api/v1/ssl/renew", sslHandler.Renew)

	// --- Audit ---
	protected.HandleFunc("/api/v1/audit/events", auditHandler.ListEvents)

	// --- Job Routes ---
	protected.Handle("/api/v1/jobs", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			jobHandler.List(w, r)
		case http.MethodPost:
			jobHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))
	protected.Handle("/api/v1/jobs/", http.HandlerFunc(jobHandler.Item))

	// --- Backup Routes ---
	protected.Handle("/api/v1/backups", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			backupHandler.List(w, r)
		case http.MethodPost:
			backupHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))
	protected.Handle("/api/v1/backups/", http.HandlerFunc(backupHandler.Item))

	// --- Notification Routes ---
	protected.Handle("/api/v1/notifications", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			notifHandler.List(w, r)
		case http.MethodPost:
			notifHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))
	protected.Handle("/api/v1/notifications/", http.HandlerFunc(notifHandler.Item))

	// --- System Routes ---
	protected.HandleFunc("/api/v1/system/disk", diskHandler.Usage)
	depsSvc := systemdeps.NewService()
	depsSvc.SetAuditor(auditSvc)
	depsHandler := systemdeps.NewHandler(depsSvc)
	if raw := strings.TrimSpace(os.Getenv("RAZAD_TRUSTED_NETWORKS")); raw != "" {
		if err := depsHandler.SetTrustedNetworks(strings.Split(raw, ",")); err != nil {
			slog.Warn("invalid RAZAD_TRUSTED_NETWORKS", "error", err)
		}
	}
	protected.HandleFunc("/api/v1/system/dependencies", depsHandler.List)
	protected.HandleFunc("/api/v1/system/dependencies/status", depsHandler.Status)
	protected.HandleFunc("/api/v1/system/dependencies/install", depsHandler.Install)
	protected.HandleFunc("/api/v1/appcenter/catalog", appcenterHandler.Catalog)
	protected.HandleFunc("/api/v1/appcenter/status", appcenterHandler.Status)
	protected.HandleFunc("/api/v1/appcenter/install", appcenterHandler.Install)

	// --- Deployment Routes ---
	protected.HandleFunc("/api/v1/deployments", deploymentHandler.List)
	protected.Handle("/api/v1/deployments/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case hasSuffix(path, "/rollback") && r.Method == http.MethodPost:
			deploymentHandler.Rollback(w, r)
		case r.Method == http.MethodGet:
			deploymentHandler.Get(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))
	protected.HandleFunc("/api/v1/ssl/certificates", sslHandler.List)
	protected.Handle("/api/v1/ssl/certificates/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case hasSuffix(path, "/status") && r.Method == http.MethodGet:
			sslHandler.Status(w, r)
		case r.Method == http.MethodGet:
			sslHandler.Get(w, r)
		case r.Method == http.MethodDelete:
			sslHandler.Delete(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	// --- Domain Routes ---
	protected.Handle("/api/v1/domains", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			domainHandler.List(w, r)
		case http.MethodPost:
			domainHandler.Create(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))
	protected.Handle("/api/v1/domains/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case hasSuffix(path, "/verify") && r.Method == http.MethodPost:
			domainHandler.Verify(w, r)
		case hasSuffix(path, "/bind") && r.Method == http.MethodPost:
			domainHandler.Bind(w, r)
		case hasSuffix(path, "/unbind") && r.Method == http.MethodPost:
			domainHandler.Unbind(w, r)
		case r.Method == http.MethodGet:
			domainHandler.Get(w, r)
		case r.Method == http.MethodPatch:
			domainHandler.Update(w, r)
		case r.Method == http.MethodDelete:
			domainHandler.Delete(w, r)
		default:
			api.WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		}
	}))

	// --- UI ---
	router.Handle("/", spaFallbackHandler(web.UI))

	// --- Server ---
	addr := net.JoinHostPort(cfg.Host, fmt.Sprintf("%d", cfg.Port))
	srv := &http.Server{
		Addr:         addr,
		Handler:      securityHeaders(enforceHTTPS(router)),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)

	// Bind before announcing or starting the scheduler: "listening" must mean
	// the socket is ours, and a port clash must not start a second set of jobs
	// against the same data directory.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("cannot listen", "addr", addr, "error", err,
			"hint", "another razad daemon may own this port; check with `ss -ltnp` or pick a free RAZAD_PORT")
		os.Exit(1)
	}
	slog.Info("listening", "addr", ln.Addr().String())

	// Background jobs tick independently of HTTP traffic.
	jobCtx, stopJobs := context.WithCancel(context.Background())
	scheduler := job.NewScheduler(jobSvc, job.TickInterval, slog.Default())
	scheduler.Start(jobCtx)

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	<-done
	slog.Info("shutting down gracefully...")

	stopJobs()
	scheduler.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("forced shutdown", "error", err)
		os.Exit(1)
	}
	slog.Info("shutdown complete")
}

type installOpts struct {
	DataDir     string
	Config      string
	Host        string
	Port        int
	ServiceName string
	User        string
	Group       string
}

func runInstall(cfg config.Config, o installOpts) {
	opts := install.DefaultOptions()
	if o.DataDir != "" {
		opts.DataDir = o.DataDir
	} else {
		opts.DataDir = cfg.DataDir
	}
	if o.Config != "" {
		opts.ConfigPath = o.Config
	}
	if o.Host != "" {
		opts.Host = o.Host
	} else {
		opts.Host = cfg.Host
	}
	if o.Port != 0 {
		opts.Port = o.Port
	} else {
		opts.Port = cfg.Port
	}
	if o.ServiceName != "" {
		opts.ServiceName = o.ServiceName
	}
	if o.User != "" {
		opts.User = o.User
	}
	if o.Group != "" {
		opts.Group = o.Group
	}

	if err := opts.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "install: invalid options: %v\n", err)
		os.Exit(1)
	}

	if err := install.EnsureUser(opts.User, opts.Group); err != nil {
		fmt.Fprintf(os.Stderr, "install: ensure user: %v\n", err)
		os.Exit(1)
	}
	if err := install.EnsureDirectories(opts); err != nil {
		fmt.Fprintf(os.Stderr, "install: ensure directories: %v\n", err)
		os.Exit(1)
	}
	if err := install.WriteConfigFile(opts); err != nil {
		fmt.Fprintf(os.Stderr, "install: write config: %v\n", err)
		os.Exit(1)
	}
	if _, err := install.WriteUnitFile(opts); err != nil {
		// On non-Linux, WriteUnitFile returns an error. Print a warning
		// rather than failing so the installer can still be tested on macOS.
		fmt.Fprintf(os.Stderr, "install: write unit (non-fatal): %v\n", err)
	}
	if _, err := install.WriteSudoers(opts); err != nil {
		// Non-Linux and images without sudo/visudo can still run the daemon;
		// only the panel's one-click update is unavailable.
		fmt.Fprintf(os.Stderr, "install: write sudoers (non-fatal): %v\n", err)
	}
	if err := install.ReloadSystemd(); err != nil {
		fmt.Fprintf(os.Stderr, "install: reload systemd: %v\n", err)
	}
	if err := install.Enable(opts); err != nil {
		fmt.Fprintf(os.Stderr, "install: enable service: %v\n", err)
	}
	fmt.Printf("razad installed: data=%s config=%s service=%s\n",
		opts.DataDir, opts.ConfigPath, opts.ServiceName)
}

func runMigrateCLI(cfg config.Config, up bool, down int, status bool) {
	db, err := database.Open(cfg.Database)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrate: open: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	switch {
	case status:
		st, err := database.Status(db)
		if err != nil {
			fmt.Fprintf(os.Stderr, "migrate: status: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("%-8s %-20s %s\n", "VERSION", "NAME", "APPLIED")
		for _, s := range st {
			fmt.Printf("%-8d %-20s %v\n", s.Version, s.Name, s.Applied)
		}
	case down > 0:
		if err := database.MigrateDown(db, down); err != nil {
			fmt.Fprintf(os.Stderr, "migrate: down: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("rolled back %d migration(s)\n", down)
	default:
		if err := database.Migrate(db); err != nil {
			fmt.Fprintf(os.Stderr, "migrate: up: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("migrations applied")
	}
}

// seedAdminIfNeeded creates the bootstrap operator once. The password comes
// from RAZAD_ADMIN_PASSWORD when set; otherwise a random one is written to a
// 0600 file in the data directory and only the path is logged.
func seedAdminIfNeeded(svc *auth.Service, dataDir string) {
	email := "admin@razad.local"
	password := strings.TrimSpace(os.Getenv("RAZAD_ADMIN_PASSWORD"))
	provided := password != ""
	created := false
	if password == "" {
		raw := make([]byte, 18)
		if _, err := rand.Read(raw); err != nil {
			slog.Error("cannot generate the bootstrap password", "error", err)
			return
		}
		password = hex.EncodeToString(raw)
	}

	user, err := svc.Register("admin", email, password)
	switch {
	case err == nil:
		created = true
	case errors.Is(err, auth.ErrEmailTaken):
		existing, lookupErr := svc.UserByEmail(email)
		if lookupErr != nil {
			slog.Warn("bootstrap admin exists but cannot be loaded", "error", lookupErr)
			return
		}
		user = existing
	default:
		slog.Warn("bootstrap admin not created", "error", err)
		return
	}
	if user == nil {
		return
	}
	if err := svc.SetOperator(user.ID, true); err != nil {
		slog.Warn("cannot mark the bootstrap admin as operator", "error", err)
	}
	if !created {
		// Upgrades from 0.12 and earlier still carry the fixed password.
		if !provided && svc.BootstrapPasswordIsDefault(email) {
			raw := make([]byte, 18)
			if _, err := rand.Read(raw); err != nil {
				slog.Error("cannot rotate the bootstrap password", "error", err)
				return
			}
			password = hex.EncodeToString(raw)
			if err := svc.ResetPassword(user.ID, password); err != nil {
				slog.Warn("cannot rotate the bootstrap password", "error", err)
				return
			}
			created = true
		} else {
			return
		}
	}

	path := filepath.Join(dataDir, "initial-admin-password.txt")
	body := fmt.Sprintf("email: %s\npassword: %s\n\nChange this password after signing in; delete this file afterwards.\n", email, password)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		slog.Warn("bootstrap admin created but the password file was not written", "error", err)
		return
	}
	slog.Info("bootstrap operator ready; the initial password is in a 0600 file", "email", email, "path", path)
}

// grantOperators marks additional accounts as daemon operators from a
// comma-separated email list. The seeded admin is always an operator; other
// accounts need this or a manual UPDATE of users.is_operator.
func grantOperators(svc *auth.Service, list string) {
	for _, email := range strings.Split(list, ",") {
		email = strings.TrimSpace(email)
		if email == "" {
			continue
		}
		user, err := svc.UserByEmail(email)
		if err != nil {
			slog.Warn("operator email not found", "email", email)
			continue
		}
		if err := svc.SetOperator(user.ID, true); err != nil {
			slog.Warn("cannot grant operator", "email", email, "error", err)
		}
	}
}

func serviceName() string {
	if v := strings.TrimSpace(os.Getenv("RAZAD_SERVICE_NAME")); v != "" {
		return v
	}
	return "razad"
}

// runUpdateCLI replaces the running binary with a release and restarts the
// unit. It must run as root; data, config and the secret key are untouched.
func runUpdateCLI(want string, noRestart bool) {
	if os.Geteuid() != 0 {
		log.Fatal("-update must run as root (try: sudo razad-daemon -update)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	repo := strings.TrimSpace(os.Getenv("RAZAD_UPDATE_REPO"))
	checker := update.NewChecker(repo)
	tag := strings.TrimSpace(want)
	if tag == "" {
		rel, err := checker.Latest(ctx)
		if err != nil {
			log.Fatalf("checking the latest release: %v", err)
		}
		tag = rel.Version
	}
	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("locating the executable: %v", err)
	}
	ver, err := update.Install(ctx, nil, repo, tag, exe)
	if err != nil {
		log.Fatalf("update failed: %v", err)
	}
	fmt.Printf("razad-daemon updated to v%s\n", ver)
	if noRestart {
		fmt.Println("restart the service to use it: systemctl restart " + serviceName())
		return
	}
	if err := exec.Command("systemctl", "restart", serviceName()).Run(); err != nil {
		log.Fatalf("installed v%s but restarting failed: %v", ver, err)
	}
}

// runPanelUpdate is the panel's only privileged path: the installer grants
// passwordless sudo for exactly these two commands.
func runPanelUpdate(ctx context.Context) error {
	exe := "/usr/local/bin/razad-daemon"
	out, err := exec.CommandContext(ctx, "sudo", "-n", exe, "-update", "-update-no-restart").CombinedOutput()
	if err != nil {
		slog.Error("panel update failed", "error", err, "output", strings.TrimSpace(string(out)))
		return fmt.Errorf("update: %w: %s", err, strings.TrimSpace(string(out)))
	}
	slog.Info("panel update installed; restarting", "output", strings.TrimSpace(string(out)))
	if err := exec.CommandContext(ctx, "sudo", "-n", "/usr/bin/systemctl", "restart", serviceName()).Run(); err != nil {
		slog.Error("panel update restart failed", "error", err)
		return fmt.Errorf("restart: %w", err)
	}
	return nil
}

func hasSuffix(path, suffix string) bool {
	n := len(path) - len(suffix)
	return n >= 0 && path[n:] == suffix
}

// isEnvKeyPath reports whether the path is /api/v1/apps/{id}/env/{key}.
func isEnvKeyPath(path string) bool {
	const prefix = "/api/v1/apps/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	rest := strings.TrimPrefix(path, prefix)
	parts := strings.Split(rest, "/")
	return len(parts) == 3 && parts[1] == "env" && parts[2] != ""
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// enforceHTTPS refuses cleartext requests from non-loopback clients. A local
// reverse proxy terminates TLS and reaches the daemon over loopback.
func enforceHTTPS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		local := err == nil && ip != nil && (ip.IsLoopback() || trustedCleartext(ip))
		if r.TLS != nil || (local && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
			next.ServeHTTP(w, r)
			return
		}
		if local {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api.WriteError(w, http.StatusUpgradeRequired, "https_required", "use HTTPS")
			return
		}
		http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
}

func trustedCleartext(ip net.IP) bool {
	raw := strings.TrimSpace(os.Getenv("RAZAD_TRUSTED_NETWORKS"))
	for _, item := range strings.Split(raw, ",") {
		_, network, err := net.ParseCIDR(strings.TrimSpace(item))
		if err == nil && network.Contains(ip) {
			return true
		}
	}
	return false
}

func spaFallbackHandler(embedFS fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// API routes
		if len(r.URL.Path) >= 4 && r.URL.Path[:4] == "/api" {
			http.NotFound(w, r)
			return
		}

		// Build path within the embed: "build" + request path
		reqPath := r.URL.Path
		if reqPath == "/" {
			reqPath = "/index.html"
		}
		embedPath := "build" + reqPath

		// Try to open the file directly in the embedded FS
		f, err := embedFS.Open(embedPath)
		if err == nil {
			f.Close()
			// Serve with correct content type
			data, readErr := fs.ReadFile(embedFS, embedPath)
			if readErr == nil {
				ctype := mimeType(embedPath)
				w.Header().Set("Content-Type", ctype)
				w.Header().Set("Cache-Control", "public, max-age=3600")
				w.Write(data)
				return
			}
		}

		// SPA fallback: serve index.html
		data, fallbackErr := fs.ReadFile(embedFS, "build/index.html")
		if fallbackErr != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(data)
	})
}

func mimeType(path string) string {
	switch {
	case hasSuffix(path, ".html"):
		return "text/html; charset=utf-8"
	case hasSuffix(path, ".js"):
		return "application/javascript"
	case hasSuffix(path, ".css"):
		return "text/css"
	case hasSuffix(path, ".json"):
		return "application/json"
	case hasSuffix(path, ".png"):
		return "image/png"
	case hasSuffix(path, ".svg"):
		return "image/svg+xml"
	case hasSuffix(path, ".woff2"):
		return "font/woff2"
	case hasSuffix(path, ".woff"):
		return "font/woff"
	default:
		return "application/octet-stream"
	}
}

// ensure strings is referenced for the strings.ContainsAny usage above
var _ = strings.ContainsAny

func runRestoreCLI(cfg config.Config, arsip string) {
	svc := backup.NewService(nil, cfg.DataDir)
	ringkas, err := svc.Restore(arsip)
	if err != nil {
		fmt.Fprintf(os.Stderr, "restore: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("restore: %s\n", ringkas)
	fmt.Println("restore: jalankan ulang daemon, lalu buka panel untuk memastikan data kembali")
}
