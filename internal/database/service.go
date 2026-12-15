package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/razad/razad/internal/crypto"
	"github.com/razad/razad/internal/process"
)

var (
	ErrNotFound       = errors.New("database: not found")
	ErrInvalidName    = errors.New("database: name is required")
	ErrQuotaExceeded  = errors.New("database: instance quota reached")
	ErrInvalidEngine  = errors.New("database: engine must be postgresql, mysql, redis, mongodb, or sqlite")
	ErrInvalidVersion = errors.New("database: version is invalid")
)

var safeNamePattern = regexp.MustCompile(`[^a-z0-9]+`)

// Service manages database instance provisioning records and runtime lifecycles.
// Auditor records credential reveals. It is an interface so this package does
// not import audit (audit imports auth, and tests of both import this package,
// which would form an import cycle).
type Auditor interface {
	Record(ctx context.Context, actorUserID, action, entityType, entityID string, metadata map[string]any) error
}

type Service struct {
	repo    *Repository
	runner  process.Runner
	dataDir string
	enc     *crypto.Encrypter
	audit   Auditor
}

// NewService creates a database service.
func NewService(repo *Repository, runner process.Runner, dataDir string) *Service {
	return &Service{repo: repo, runner: runner, dataDir: dataDir}
}

// SetAuditor attaches an audit recorder so credential reveals are logged. The
// reveal is the only path that returns a password in clear text, so it needs a
// trail independent of the HTTP access log.
func (s *Service) SetAuditor(auditor Auditor) { s.audit = auditor }

// SetEncrypter installs the Encrypter used to protect database credentials at
// rest. Without an encrypter, passwords and connection strings are persisted
// in plaintext (legacy behavior); with one, they are stored as ciphertext
// and only exposed via RevealCredential.
func (s *Service) SetEncrypter(enc *crypto.Encrypter) {
	s.enc = enc
}

type dbDefaults struct {
	host       string
	port       int
	version    string
	deployable bool
}

func defaultSpec(engine string) (dbDefaults, bool) {
	switch normalizeEngine(engine) {
	case "postgresql":
		return dbDefaults{host: "127.0.0.1", port: 5432, version: "16", deployable: true}, true
	case "mysql":
		return dbDefaults{host: "127.0.0.1", port: 3306, version: "8.0", deployable: true}, true
	case "redis":
		return dbDefaults{host: "127.0.0.1", port: 6379, version: "7", deployable: true}, true
	case "mongodb":
		return dbDefaults{host: "127.0.0.1", port: 27017, version: "7", deployable: true}, true
	case "sqlite":
		return dbDefaults{host: "127.0.0.1", port: 0, version: "3", deployable: false}, true
	default:
		return dbDefaults{}, false
	}
}

func normalizeEngine(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "postgresql", "pg":
		return "postgresql"
	case "mysql":
		return "mysql"
	case "redis":
		return "redis"
	case "mongo", "mongodb":
		return "mongodb"
	case "sqlite", "sqlite3":
		return "sqlite"
	default:
		return ""
	}
}

func randomHexString(bytes int) string {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "deadbeef"
	}
	return hex.EncodeToString(buf)
}

func sanitizeDBName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = safeNamePattern.ReplaceAllString(name, "_")
	name = strings.Trim(name, "_")
	if name == "" {
		name = "database"
	}
	return name
}

func makeDatabaseName(name string) string {
	return fmt.Sprintf("%s_%s", sanitizeDBName(name), randomHexString(3))
}

func makeUsername(name string) string {
	return fmt.Sprintf("db_%s", sanitizeDBName(name))
}

func (s *Service) baseDir() string {
	if strings.TrimSpace(s.dataDir) == "" {
		return os.TempDir()
	}
	return s.dataDir
}

func (s *Service) instanceDir(id string) string {
	return filepath.Join(s.baseDir(), "databases", id)
}

func (s *Service) instanceDataDir(id string) string {
	return filepath.Join(s.instanceDir(id), "data")
}

func (s *Service) sqlitePath(id string) string {
	return filepath.Join(s.instanceDir(id), "database.db")
}

func allocatePort(host string) (int, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("database: unexpected address type %T", ln.Addr())
	}
	return addr.Port, nil
}

// plaintextConnString builds a connection string from plaintext fields.
func plaintextConnString(inst *Instance, runtimeDir string) string {
	switch inst.Engine {
	case "postgresql":
		return fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable", inst.Username, inst.Password, inst.Host, inst.Port, inst.DatabaseName)
	case "mysql":
		return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true", inst.Username, inst.Password, inst.Host, inst.Port, inst.DatabaseName)
	case "redis":
		return fmt.Sprintf("redis://:%s@%s:%d/0", inst.Password, inst.Host, inst.Port)
	case "mongodb":
		return fmt.Sprintf("mongodb://%s:%s@%s:%d/%s?authSource=admin", inst.Username, inst.Password, inst.Host, inst.Port, inst.DatabaseName)
	case "sqlite":
		return fmt.Sprintf("file:%s", filepath.Clean(filepath.Join(runtimeDir, "database.db")))
	default:
		return ""
	}
}

func postgresBinaries() (string, string) {
	initdb := "initdb"
	postgres := "postgres"
	if path, err := exec.LookPath("initdb"); err == nil {
		initdb = path
		postgres = filepath.Join(filepath.Dir(path), "postgres")
		return initdb, postgres
	}
	matches, _ := filepath.Glob("/usr/lib/postgresql/*/bin/initdb")
	if len(matches) > 0 {
		sort.Strings(matches)
		initdb = matches[len(matches)-1]
		postgres = filepath.Join(filepath.Dir(initdb), "postgres")
	}
	return initdb, postgres
}

func (s *Service) engineCommand(inst *Instance, runtimeDir string) (string, error) {
	dataDir := filepath.Join(runtimeDir, "data")
	switch inst.Engine {
	case "postgresql":
		hba := filepath.Join(runtimeDir, "pg_hba.conf")
		content := "local all all scram-sha-256\nhost all all 127.0.0.1/32 scram-sha-256\nhost all all ::1/128 scram-sha-256\n"
		if err := os.WriteFile(hba, []byte(content), 0o600); err != nil {
			return "", fmt.Errorf("database: write pg_hba: %w", err)
		}
		pwfile := filepath.Join(runtimeDir, "initdb.pw")
		if err := os.WriteFile(pwfile, []byte(inst.Password+"\n"), 0o600); err != nil {
			return "", fmt.Errorf("database: write initdb password: %w", err)
		}
		runDir := filepath.Join(runtimeDir, "run")
		initdb, postgres := postgresBinaries()
		return fmt.Sprintf("if [ ! -f %s/PG_VERSION ]; then %s -D %s -U %s --auth-local=scram-sha-256 --auth-host=scram-sha-256 --pwfile=%s; fi; exec %s -D %s -p %d -h %s -k %s -c hba_file=%s -c password_encryption=scram-sha-256", dataDir, initdb, dataDir, inst.Username, pwfile, postgres, dataDir, inst.Port, inst.Host, runDir, hba), nil
	case "mysql":
		runDir := filepath.Join(runtimeDir, "run")
		initSQL := filepath.Join(runtimeDir, "mysql-init.sql")
		sql := fmt.Sprintf("ALTER USER 'root'@'localhost' IDENTIFIED BY '%s';\nDELETE FROM mysql.user WHERE User='';\nDROP DATABASE IF EXISTS test;\nFLUSH PRIVILEGES;\n", inst.Password)
		if err := os.WriteFile(initSQL, []byte(sql), 0o600); err != nil {
			return "", fmt.Errorf("database: write mysql init: %w", err)
		}
		return fmt.Sprintf("if [ ! -d %s/mysql ]; then mysqld --initialize-insecure --datadir=%s; fi; exec mysqld --datadir=%s --port=%d --bind-address=%s --socket=%s --pid-file=%s --init-file=%s", dataDir, dataDir, dataDir, inst.Port, inst.Host, filepath.Join(runDir, "mysqld.sock"), filepath.Join(runDir, "mysqld.pid"), initSQL), nil
	case "redis":
		conf := filepath.Join(runtimeDir, "redis.conf")
		content := fmt.Sprintf("bind %s\nport %d\nprotected-mode yes\ndaemonize no\ndir %s\ndbfilename dump.rdb\nrequirepass %s\nrename-command CONFIG \"\"\nrename-command MODULE \"\"\nrename-command DEBUG \"\"\n", inst.Host, inst.Port, dataDir, inst.Password)
		if err := os.WriteFile(conf, []byte(content), 0o600); err != nil {
			return "", fmt.Errorf("database: write redis config: %w", err)
		}
		return "redis-server " + conf, nil
	case "mongodb":
		runDir := filepath.Join(runtimeDir, "run")
		initJS := filepath.Join(runtimeDir, "mongo-init.js")
		js := fmt.Sprintf("db.getSiblingDB('admin').createUser({user:'%s',pwd:'%s',roles:[{role:'root',db:'admin'}]});\n", inst.Username, inst.Password)
		if err := os.WriteFile(initJS, []byte(js), 0o600); err != nil {
			return "", fmt.Errorf("database: write mongo init: %w", err)
		}
		return fmt.Sprintf("if [ ! -f %s/.razad-admin ]; then mongod --dbpath=%s --port=%d --bind_ip=%s --fork --logpath=%s; SHELL=$(command -v mongosh || command -v mongo); $SHELL --quiet --host %s --port %d --file %s; mongod --dbpath=%s --shutdown; touch %s/.razad-admin; fi; exec mongod --dbpath=%s --port=%d --bind_ip=%s --auth", dataDir, dataDir, inst.Port, inst.Host, filepath.Join(runDir, "mongo-init.log"), inst.Host, inst.Port, initJS, dataDir, dataDir, dataDir, inst.Port, inst.Host), nil
	case "sqlite":
		return "", nil
	default:
		return "", ErrInvalidEngine
	}
}

func (s *Service) prepareRuntimeDirs(inst *Instance) error {
	dir := s.instanceDataDir(inst.ID)
	if err := os.MkdirAll(s.instanceDir(inst.ID), 0o750); err != nil {
		return fmt.Errorf("database: create instance dir: %w", err)
	}
	_ = os.Chmod(s.instanceDir(inst.ID), 0o750)
	if err := os.MkdirAll(dir, 0o770); err != nil {
		return fmt.Errorf("database: create data dir: %w", err)
	}
	_ = os.Chmod(dir, 0o770)
	if inst.Engine == "sqlite" {
		path := s.sqlitePath(inst.ID)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return fmt.Errorf("database: create sqlite file: %w", err)
		}
		_ = f.Close()
		if err := os.Chmod(path, 0o600); err != nil {
			return fmt.Errorf("database: secure sqlite file: %w", err)
		}
	}
	return nil
}

// encryptSecret encrypts a value if an Encrypter is configured; otherwise it
// returns the plaintext unchanged. This keeps backward compatibility with
// tests that don't install crypto.
// HardenPermissions fixes permissions on instances created by older versions.
func (s *Service) HardenPermissions() error {
	root := filepath.Join(s.baseDir(), "databases")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		_ = os.Chmod(dir, 0o750)
		_ = os.Chmod(filepath.Join(dir, "data"), 0o770)
		_ = os.Chmod(filepath.Join(dir, "database.db"), 0o600)
	}
	return nil
}

func (s *Service) encryptSecret(plaintext string) (string, error) {
	if s.enc == nil {
		return plaintext, nil
	}
	out, err := s.enc.Encrypt([]byte(plaintext))
	if err != nil {
		return "", fmt.Errorf("database: encrypt: %w", err)
	}
	return out, nil
}

// decryptSecret decrypts a value if an Encrypter is configured. If no
// encrypter is set, the value is returned as-is (legacy plaintext).
func (s *Service) decryptSecret(value string) (string, error) {
	if s.enc == nil {
		return value, nil
	}
	out, err := s.enc.Decrypt(value)
	if err != nil {
		// Fall back to plaintext — may indicate legacy row or wrong key.
		return value, nil
	}
	return string(out), nil
}

// materializeSecrets decrypts an Instance for in-memory use. The result is
// suitable for response shaping or runtime operations. The on-disk row is
// left untouched.
func (s *Service) materializeSecrets(inst *Instance) (*Instance, error) {
	if inst == nil {
		return nil, nil
	}
	pw, err := s.decryptSecret(inst.Password)
	if err != nil {
		return nil, err
	}
	cs, err := s.decryptSecret(inst.ConnectionString)
	if err != nil {
		return nil, err
	}
	out := *inst
	out.Password = pw
	out.ConnectionString = cs
	return &out, nil
}

// persistCreated encrypts secrets and writes the row.
func (s *Service) persistCreated(userID string, inst *Instance) (*Instance, error) {
	encInst := *inst
	if pw, err := s.encryptSecret(inst.Password); err == nil {
		encInst.Password = pw
	}
	if cs, err := s.encryptSecret(inst.ConnectionString); err == nil {
		encInst.ConnectionString = cs
	}
	created, err := s.repo.createForUser(userID, &encInst)
	if err != nil {
		return nil, err
	}
	// Returned instance is encrypted at rest; materialize for caller.
	return s.materializeSecrets(created)
}

type portStopper interface {
	StopPort(ctx context.Context, name string, port int) error
}

type portStarter interface {
	StartPort(ctx context.Context, name, command string, env []string, workDir string, port int, engine string) error
}

func (s *Service) startEngine(ctx context.Context, inst *Instance, command, runtimeDir string) error {
	if starter, ok := s.runner.(portStarter); ok {
		return starter.StartPort(ctx, inst.ID, command, nil, runtimeDir, inst.Port, inst.Engine)
	}
	return s.runner.Start(ctx, inst.ID, command, nil, runtimeDir)
}

func (s *Service) deploy(ctx context.Context, inst *Instance) (*Instance, error) {
	spec, ok := defaultSpec(inst.Engine)
	if !ok {
		return nil, ErrInvalidEngine
	}
	if !spec.deployable {
		if err := s.repo.updateStatus(inst.ID, inst.OwnerUserID, "provisioned"); err != nil {
			return nil, err
		}
		updated, err := s.repo.findByIDForUser(inst.OwnerUserID, inst.ID)
		if err != nil {
			return nil, err
		}
		return s.materializeSecrets(updated)
	}
	if s.runner == nil {
		return nil, fmt.Errorf("database: no process runner configured")
	}

	runtimeDir := s.instanceDir(inst.ID)
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		return nil, fmt.Errorf("database: create runtime dir: %w", err)
	}
	if err := os.MkdirAll(s.instanceDataDir(inst.ID), 0o755); err != nil {
		return nil, fmt.Errorf("database: create data dir: %w", err)
	}

	command, err := s.engineCommand(inst, runtimeDir)
	if err != nil {
		return nil, err
	}
	if err := s.startEngine(ctx, inst, command, runtimeDir); err != nil {
		_ = s.repo.updateStatus(inst.ID, inst.OwnerUserID, "failed")
		return nil, fmt.Errorf("database: start %s: %w", inst.Engine, err)
	}
	if err := s.repo.updateStatus(inst.ID, inst.OwnerUserID, "running"); err != nil {
		return nil, err
	}
	updated, err := s.repo.findByIDForUser(inst.OwnerUserID, inst.ID)
	if err != nil {
		return nil, err
	}
	return s.materializeSecrets(updated)
}

// Credentials is the decrypted credential bundle returned to authorized
// callers. It is the only API response shape that exposes plaintext
// passwords.
type Credentials struct {
	InstanceID       string `json:"instance_id"`
	Username         string `json:"username"`
	Password         string `json:"password"`
	Database         string `json:"database"`
	Host             string `json:"host"`
	Port             int    `json:"port"`
	ConnectionString string `json:"connection_string"`
	Engine           string `json:"engine"`
}

func credentialsFrom(inst *Instance) *Credentials {
	return &Credentials{
		InstanceID:       inst.ID,
		Username:         inst.Username,
		Password:         inst.Password,
		Database:         inst.DatabaseName,
		Host:             inst.Host,
		Port:             inst.Port,
		ConnectionString: inst.ConnectionString,
		Engine:           inst.Engine,
	}
}

// InitialCredentials returns the credentials once, right after provisioning.
// It is not audited as a reveal: the caller just created the instance and the
// password has never been shown before.
func (s *Service) InitialCredentials(userID, id string) (*Credentials, error) {
	inst, err := s.Get(userID, id)
	if err != nil {
		return nil, err
	}
	return credentialsFrom(inst), nil
}

// RevealCredential returns the decrypted credentials for an instance and
// records the reveal. The caller must already have authorization (the user
// owns the instance).
func (s *Service) RevealCredential(userID, id string) (*Credentials, error) {
	inst, err := s.Get(userID, id)
	if err != nil {
		return nil, err
	}
	if s.audit != nil {
		_ = s.audit.Record(context.Background(), userID, "database.reveal_credentials", "database", inst.ID, map[string]any{
			"engine": inst.Engine,
			"name":   inst.Name,
		})
	}
	return credentialsFrom(inst), nil
}

// SafeInstance is a JSON-safe representation that always masks secrets. Use
// this when returning instance lists/details through HTTP.
type SafeInstance struct {
	ID            string `json:"id"`
	OwnerUserID   string `json:"owner_user_id"`
	Name          string `json:"name"`
	Engine        string `json:"engine"`
	Version       string `json:"version"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username"`
	DatabaseName  string `json:"database_name"`
	Status        string `json:"status"`
	HasPassword   bool   `json:"has_password"`
	HasConnection bool   `json:"has_connection_string"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// SafeMaterialize converts an Instance into a SafeInstance, dropping the
// password and connection string entirely.
func SafeMaterialize(inst *Instance) SafeInstance {
	if inst == nil {
		return SafeInstance{}
	}
	return SafeInstance{
		ID:            inst.ID,
		OwnerUserID:   inst.OwnerUserID,
		Name:          inst.Name,
		Engine:        inst.Engine,
		Version:       inst.Version,
		Host:          inst.Host,
		Port:          inst.Port,
		Username:      inst.Username,
		DatabaseName:  inst.DatabaseName,
		Status:        inst.Status,
		HasPassword:   inst.Password != "",
		HasConnection: inst.ConnectionString != "",
		CreatedAt:     inst.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:     inst.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// List returns all database instances visible to the user with secrets
// materialized in memory (caller should not serialize the password directly).
func (s *Service) List(userID string) ([]Instance, error) {
	instances, err := s.repo.listForUser(userID)
	if err != nil {
		return nil, err
	}
	if instances == nil {
		return []Instance{}, nil
	}
	out := make([]Instance, 0, len(instances))
	for _, inst := range instances {
		m, err := s.materializeSecrets(&inst)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, nil
}

// Create provisions a new database instance record and starts the backing service when supported.
func (s *Service) Create(userID string, req CreateRequest) (*Instance, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrInvalidName
	}

	const maxInstancesPerOwner = 20
	if n, err := s.repo.CountByOwner(userID); err == nil && n >= maxInstancesPerOwner {
		return nil, ErrQuotaExceeded
	}

	engine := normalizeEngine(req.Engine)
	defaults, ok := defaultSpec(engine)
	if !ok {
		return nil, ErrInvalidEngine
	}

	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = defaults.version
	}
	if engine == "sqlite" && version == "" {
		version = "3"
	}

	port := defaults.port
	if defaults.deployable {
		allocated, err := allocatePort(defaults.host)
		if err != nil {
			return nil, fmt.Errorf("database: allocate port: %w", err)
		}
		port = allocated
	}

	inst := &Instance{
		ID:           randomHexString(16),
		OwnerUserID:  userID,
		Name:         name,
		Engine:       engine,
		Version:      version,
		Host:         defaults.host,
		Port:         port,
		Username:     makeUsername(name),
		Password:     randomHexString(16),
		DatabaseName: makeDatabaseName(name),
		Status:       "provisioning",
	}
	if engine == "sqlite" {
		inst.Status = "provisioned"
	}
	inst.ConnectionString = plaintextConnString(inst, s.instanceDir(inst.ID))

	if err := s.prepareRuntimeDirs(inst); err != nil {
		return nil, err
	}

	created, err := s.persistCreated(userID, inst)
	if err != nil {
		return nil, err
	}

	if engine == "sqlite" {
		return created, nil
	}

	return s.deploy(context.Background(), created)
}

// Get retrieves a database instance for the current user with secrets
// materialized.
func (s *Service) Get(userID, id string) (*Instance, error) {
	inst, err := s.repo.findByIDForUser(userID, id)
	if err != nil {
		return nil, ErrNotFound
	}
	return s.materializeSecrets(inst)
}

// Deploy starts or re-provisions a database instance.
func (s *Service) Deploy(userID, id string) (*Instance, error) {
	inst, err := s.Get(userID, id)
	if err != nil {
		return nil, err
	}
	if err := s.prepareRuntimeDirs(inst); err != nil {
		return nil, err
	}
	return s.deploy(context.Background(), inst)
}

// Stop stops a running database instance.
func (s *Service) Stop(userID, id string) (*Instance, error) {
	inst, err := s.Get(userID, id)
	if err != nil {
		return nil, err
	}
	if inst.Engine == "sqlite" {
		return inst, nil
	}
	if s.runner == nil {
		return nil, fmt.Errorf("database: no process runner configured")
	}
	if err := s.runner.Stop(context.Background(), id); err != nil {
		return nil, fmt.Errorf("database: stop %s: %w", inst.Engine, err)
	}
	if err := s.repo.updateStatus(inst.ID, inst.OwnerUserID, "stopped"); err != nil {
		return nil, err
	}
	updated, err := s.repo.findByIDForUser(inst.OwnerUserID, inst.ID)
	if err != nil {
		return nil, err
	}
	return s.materializeSecrets(updated)
}

// Restart restarts a database instance.
func (s *Service) Restart(userID, id string) (*Instance, error) {
	inst, err := s.Get(userID, id)
	if err != nil {
		return nil, err
	}
	if inst.Engine == "sqlite" {
		return inst, nil
	}
	if s.runner == nil {
		return nil, fmt.Errorf("database: no process runner configured")
	}
	command, err := s.engineCommand(inst, s.instanceDir(inst.ID))
	if err != nil {
		return nil, err
	}
	_ = s.runner.Stop(context.Background(), id)
	if err := s.startEngine(context.Background(), inst, command, s.instanceDir(inst.ID)); err != nil {
		_ = s.repo.updateStatus(inst.ID, inst.OwnerUserID, "failed")
		return nil, fmt.Errorf("database: restart %s: %w", inst.Engine, err)
	}
	if err := s.repo.updateStatus(inst.ID, inst.OwnerUserID, "running"); err != nil {
		return nil, err
	}
	updated, err := s.repo.findByIDForUser(inst.OwnerUserID, inst.ID)
	if err != nil {
		return nil, err
	}
	return s.materializeSecrets(updated)
}

// Status refreshes the database instance status from the runner.
func (s *Service) Status(userID, id string) (*Instance, error) {
	inst, err := s.Get(userID, id)
	if err != nil {
		return nil, err
	}
	if inst.Engine == "sqlite" {
		if err := s.repo.updateStatus(inst.ID, inst.OwnerUserID, "provisioned"); err != nil {
			return nil, err
		}
		updated, err := s.repo.findByIDForUser(inst.OwnerUserID, inst.ID)
		if err != nil {
			return nil, err
		}
		return s.materializeSecrets(updated)
	}
	if s.runner == nil {
		return nil, fmt.Errorf("database: no process runner configured")
	}
	state, err := s.runner.Status(context.Background(), id)
	if err != nil {
		return nil, err
	}
	status := string(state)
	if status == "" {
		status = "unknown"
	}
	if err := s.repo.updateStatus(inst.ID, inst.OwnerUserID, status); err != nil {
		return nil, err
	}
	updated, err := s.repo.findByIDForUser(inst.OwnerUserID, inst.ID)
	if err != nil {
		return nil, err
	}
	return s.materializeSecrets(updated)
}

// Delete removes a database instance owned by the user.
func (s *Service) Delete(userID, id string) error {
	inst, err := s.Get(userID, id)
	if err != nil {
		return err
	}
	if inst.Engine != "sqlite" && s.runner != nil {
		if stopper, ok := s.runner.(portStopper); ok {
			_ = stopper.StopPort(context.Background(), id, inst.Port)
		} else {
			_ = s.runner.Stop(context.Background(), id)
		}
	}
	if err := s.repo.deleteForUser(userID, id); err != nil {
		return ErrNotFound
	}
	if remover, ok := s.runner.(interface {
		RemoveService(context.Context, string, int) error
	}); ok {
		_ = remover.RemoveService(context.Background(), id, inst.Port)
	} else {
		_ = os.RemoveAll(s.instanceDir(id))
	}
	return nil
}
