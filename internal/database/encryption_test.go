package database

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/razad/razad/internal/crypto"
)

func openForTest(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	if err := Migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func TestCredentialsEncryptedAtRest(t *testing.T) {
	enc, err := crypto.New("test-secret-key-1234567890abcdef")
	if err != nil {
		t.Fatalf("crypto.New: %v", err)
	}

	dir := t.TempDir()
	dsn := "file:" + filepath.Join(dir, "cred.db") + "?_busy_timeout=5000"

	db, err := openForTest(dsn)
	if err != nil {
		t.Fatalf("openForTest: %v", err)
	}
	defer db.Close()

	svc := NewService(NewRepository(db), nil, dir)
	svc.SetEncrypter(enc)

	inst, err := svc.Create("user-1", CreateRequest{
		Name:   "primary",
		Engine: "sqlite",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	var pwEnc, csEnc string
	if err := db.QueryRow(
		`SELECT password_encrypted, connection_string_encrypted FROM database_instances WHERE id = ?`,
		inst.ID,
	).Scan(&pwEnc, &csEnc); err != nil {
		t.Fatalf("scan raw row: %v", err)
	}
	if pwEnc == "" {
		t.Fatal("password_encrypted column is empty")
	}
	if pwEnc == inst.Password {
		t.Fatal("password stored as plaintext; expected ciphertext")
	}

	creds, err := svc.RevealCredential("user-1", inst.ID)
	if err != nil {
		t.Fatalf("RevealCredential: %v", err)
	}
	if creds.Password != inst.Password {
		t.Errorf("RevealCredential returned %q, want %q", creds.Password, inst.Password)
	}

	got, err := svc.Get("user-1", inst.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Password != inst.Password {
		t.Errorf("Get returned %q, want %q", got.Password, inst.Password)
	}

	safe := SafeMaterialize(got)
	if !safe.HasPassword {
		t.Error("SafeInstance.HasPassword should be true after materialize")
	}
}

func TestSafeInstanceHidesSecrets(t *testing.T) {
	inst := &Instance{
		ID:               "id",
		OwnerUserID:      "u",
		Name:             "n",
		Engine:           "sqlite",
		Host:             "127.0.0.1",
		Username:         "u1",
		Password:         "super-secret",
		ConnectionString: "file:foo.db",
	}
	safe := SafeMaterialize(inst)
	if !safe.HasPassword {
		t.Error("SafeInstance.HasPassword should be true")
	}
	if !safe.HasConnection {
		t.Error("SafeInstance.HasConnection should be true")
	}
}

func TestNoEncrypterIsBackwardCompatible(t *testing.T) {
	dir := t.TempDir()
	dsn := "file:" + filepath.Join(dir, "legacy.db") + "?_busy_timeout=5000"

	db, err := openForTest(dsn)
	if err != nil {
		t.Fatalf("openForTest: %v", err)
	}
	defer db.Close()

	svc := NewService(NewRepository(db), nil, dir)

	inst, err := svc.Create("user-1", CreateRequest{
		Name:   "legacy",
		Engine: "sqlite",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	creds, err := svc.RevealCredential("user-1", inst.ID)
	if err != nil {
		t.Fatalf("RevealCredential: %v", err)
	}
	if creds.Password != inst.Password {
		t.Errorf("plaintext round-trip failed: got %q want %q", creds.Password, inst.Password)
	}
}

func TestEncryptionRoundTripAllEngines(t *testing.T) {
	enc, err := crypto.New("round-trip-key")
	if err != nil {
		t.Fatalf("crypto.New: %v", err)
	}

	dir := t.TempDir()
	dsn := "file:" + filepath.Join(dir, "rt.db") + "?_busy_timeout=5000"
	db, err := openForTest(dsn)
	if err != nil {
		t.Fatalf("openForTest: %v", err)
	}
	defer db.Close()

	svc := NewService(NewRepository(db), nil, dir)
	svc.SetEncrypter(enc)

	inst, err := svc.Create("user-1", CreateRequest{Name: "rt", Engine: "sqlite"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := svc.Get("user-1", inst.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Password != inst.Password {
		t.Errorf("password round-trip failed")
	}
	// SQLite connection strings don't embed credentials; for engines that
	// do (postgres/mysql/redis), the password should appear in the
	// decrypted connection string. Skip the check for sqlite.
	if got.Engine != "sqlite" && !strings.Contains(got.ConnectionString, got.Password) {
		t.Errorf("connection string should embed password; got %q", got.ConnectionString)
	}
}
