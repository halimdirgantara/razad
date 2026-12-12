package policies

import (
	"database/sql"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/razad/razad/internal/database"
)

func siapkan(t *testing.T) (*Service, string) {
	t.Helper()

	db, err := sql.Open("sqlite3", t.TempDir()+"/razad-policies.db")
	if err != nil {
		t.Fatalf("buka db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrasi: %v", err)
	}

	// Override butuh organisasi dan pengguna nyata (foreign key).
	if _, err := db.Exec(`INSERT INTO users (id, name, email, password_hash) VALUES ('u1','Satu','satu@example.com','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO organizations (id, name, slug, owner_user_id) VALUES ('o1','Rumah','rumah','u1')`); err != nil {
		t.Fatal(err)
	}

	return NewService(NewRepository(db)), "o1"
}

func TestValidasiNilai(t *testing.T) {
	if v, err := Validate("deploy_disabled", " TRUE "); err != nil || v != "true" {
		t.Errorf("bool: %q %v", v, err)
	}
	if _, err := Validate("deploy_disabled", "kadang"); err == nil {
		t.Error("bool ngawur harus ditolak")
	}
	if v, err := Validate("max_running_apps", "5"); err != nil || v != "5" {
		t.Errorf("int: %q %v", v, err)
	}
	for _, salah := range []string{"-1", "51", "banyak"} {
		if _, err := Validate("max_running_apps", salah); err == nil {
			t.Errorf("int %q harus ditolak", salah)
		}
	}
	if v, err := Validate("allowed_runtimes", "Node, GO ,node"); err != nil || v != "node,go" {
		t.Errorf("runtimes: %q %v", v, err)
	}
	if _, err := Validate("allowed_runtimes", ""); err == nil {
		t.Error("daftar runtime kosong harus ditolak")
	}
	if _, err := Validate("allowed_runtimes", "node,cobol"); err == nil {
		t.Error("runtime tak dikenal harus ditolak")
	}
	if _, err := Validate("tidak_ada", "x"); err != ErrUnknownPolicy {
		t.Errorf("kunci asing: %v", err)
	}
}

func TestSetDanDeleteMengubahNilaiEfektif(t *testing.T) {
	svc, org := siapkan(t)

	daftar, err := svc.Effective(org)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range daftar {
		if e.Overridden {
			t.Errorf("awal tanpa override: %#v", e)
		}
	}

	if err := svc.Set(org, "deploy_disabled", "true", "u1"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := svc.Set(org, "max_running_apps", "2", "u1"); err != nil {
		t.Fatalf("set max: %v", err)
	}

	daftar, _ = svc.Effective(org)
	for _, e := range daftar {
		if e.Spec.Key == "deploy_disabled" {
			if e.Value != "true" || !e.Overridden {
				t.Errorf("deploy_disabled tidak berlaku: %#v", e)
			}
			if e.UpdatedBy != "u1" || e.UpdatedAt == nil {
				t.Errorf("updated_by salah: %#v", e)
			}
		}
	}

	if err := svc.Delete(org, "deploy_disabled"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	daftar, _ = svc.Effective(org)
	for _, e := range daftar {
		if e.Spec.Key == "deploy_disabled" && (e.Value != "false" || e.Overridden) {
			t.Errorf("setelah delete harus kembali ke default: %#v", e)
		}
	}
}

func TestCheckStart(t *testing.T) {
	svc, org := siapkan(t)

	if err := svc.CheckStart(org, "node", 0); err != nil {
		t.Errorf("tanpa override harus lolos: %v", err)
	}

	_ = svc.Set(org, "allowed_runtimes", "node,go", "u1")
	if err := svc.CheckStart(org, "node", 0); err != nil {
		t.Errorf("node diizinkan: %v", err)
	}
	if err := svc.CheckStart(org, "python", 0); err == nil {
		t.Error("python harus ditolak")
	}
	if err := svc.CheckStart(org, "unknown", 0); err != nil {
		t.Errorf("runtime tak dikenal tidak diblokir tebakan: %v", err)
	}

	_ = svc.Set(org, "max_running_apps", "1", "u1")
	if err := svc.CheckStart(org, "node", 0); err != nil {
		t.Errorf("di bawah batas harus lolos: %v", err)
	}
	if err := svc.CheckStart(org, "node", 1); err != ErrTooManyApps {
		t.Errorf("batas tercapai harus ErrTooManyApps, dapat %v", err)
	}

	_ = svc.Set(org, "deploy_disabled", "true", "u1")
	if err := svc.CheckStart(org, "node", 0); err != ErrDeployDisabled {
		t.Errorf("deploy dimatikan harus ErrDeployDisabled, dapat %v", err)
	}
	if err := svc.DeployDisabled(org); err != ErrDeployDisabled {
		t.Errorf("DeployDisabled salah: %v", err)
	}
}
