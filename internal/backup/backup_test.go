package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/razad/razad/internal/database"

	_ "github.com/mattn/go-sqlite3"
)

func siapkan(t *testing.T) (*Service, *sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(dir, "razad.db"))
	if err != nil {
		t.Fatalf("buka db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrasi: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE catatan (isi TEXT); INSERT INTO catatan VALUES ('awal')`); err != nil {
		t.Fatalf("siapkan tabel: %v", err)
	}

	svc := NewService(db, dir)
	detik := 0
	svc.now = func() time.Time {
		detik++
		return time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC).Add(time.Duration(detik) * time.Second)
	}
	return svc, db, dir
}

func TestCreateDatabase(t *testing.T) {
	svc, _, dir := siapkan(t)

	b, err := svc.Create(context.Background(), KindDatabase)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if b.Status != StatusSuccess {
		t.Fatalf("status: %s (%s)", b.Status, b.Error)
	}
	if b.SizeBytes <= 0 {
		t.Error("ukuran kosong")
	}

	arsip := svc.Path(b)
	if _, err := os.Stat(arsip); err != nil {
		t.Fatalf("arsip tidak ada: %v", err)
	}
	if filepath.Dir(arsip) != filepath.Join(dir, "backups") {
		t.Errorf("arsip di luar folder backups: %s", arsip)
	}

	salin, err := sql.Open("sqlite3", arsip)
	if err != nil {
		t.Fatalf("buka arsip: %v", err)
	}
	defer salin.Close()
	var isi string
	if err := salin.QueryRow(`SELECT isi FROM catatan`).Scan(&isi); err != nil {
		t.Fatalf("arsip tidak berisi data: %v", err)
	}
	if isi != "awal" {
		t.Errorf("isi: %q", isi)
	}

	daftar, err := svc.List(10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(daftar) != 1 || daftar[0].ID != b.ID {
		t.Errorf("list: %+v", daftar)
	}
}

func TestCreateData(t *testing.T) {
	svc, _, dir := siapkan(t)
	if err := os.MkdirAll(filepath.Join(dir, "logs", "uji"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "logs", "uji", "app.log"), []byte("halo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	b, err := svc.Create(context.Background(), KindData)
	if err != nil {
		t.Fatalf("create data: %v", err)
	}

	isi, err := bacaArsip(svc.Path(b))
	if err != nil {
		t.Fatalf("baca arsip: %v", err)
	}
	perlu := map[string]bool{"razad.db": false, "logs/uji/app.log": false}
	for nama := range isi {
		if _, ada := perlu[nama]; ada {
			perlu[nama] = true
		}
		if nama == "backups" || nama == "backups/" {
			t.Error("folder backups ikut terarsip")
		}
	}
	for nama, ada := range perlu {
		if !ada {
			t.Errorf("arsip tidak memuat %s", nama)
		}
	}
}

func TestPruneMenjagaBatas(t *testing.T) {
	svc, _, _ := siapkan(t)
	svc.keep = 2

	pertama, err := svc.Create(context.Background(), KindDatabase)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.Create(context.Background(), KindDatabase); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.Create(context.Background(), KindDatabase); err != nil {
		t.Fatalf("create: %v", err)
	}

	daftar, err := svc.List(10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(daftar) != 2 {
		t.Fatalf("sisa baris: %d, mau 2", len(daftar))
	}
	if _, err := os.Stat(svc.Path(pertama)); !os.IsNotExist(err) {
		t.Errorf("arsip tertua masih ada: %v", err)
	}
}

func TestRestoreDatabase(t *testing.T) {
	svc, db, dir := siapkan(t)
	b, err := svc.Create(context.Background(), KindDatabase)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if _, err := db.Exec(`INSERT INTO catatan VALUES ('sesudah')`); err != nil {
		t.Fatal(err)
	}

	ringkas, err := svc.Restore(svc.Path(b))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if ringkas == "" {
		t.Error("ringkasan kosong")
	}

	// Buka ulang file hasil restore dan hitung barisnya.
	pulih, err := sql.Open("sqlite3", filepath.Join(dir, "razad.db"))
	if err != nil {
		t.Fatalf("buka hasil: %v", err)
	}
	defer pulih.Close()
	var jumlah int
	if err := pulih.QueryRow(`SELECT COUNT(*) FROM catatan`).Scan(&jumlah); err != nil {
		t.Fatalf("hitung: %v", err)
	}
	if jumlah != 1 {
		t.Errorf("baris setelah restore: %d, mau 1", jumlah)
	}
}

func TestRestoreMenolakBerkasRusak(t *testing.T) {
	svc, _, dir := siapkan(t)
	rusak := filepath.Join(dir, "rusak.db")
	if err := os.WriteFile(rusak, []byte("bukan database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(rusak); err == nil {
		t.Fatal("mau error untuk berkas rusak")
	}
}

func TestCreateKindTakDikenal(t *testing.T) {
	svc, _, _ := siapkan(t)
	if _, err := svc.Create(context.Background(), "aneh"); err == nil {
		t.Fatal("mau error untuk kind tak dikenal")
	}
}

func bacaArsip(path string) (map[string]int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	out := map[string]int64{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out[hdr.Name] = hdr.Size
	}
}

func TestDuaBackupPadaDetikSama(t *testing.T) {
	svc, _, _ := siapkan(t)
	// Waktu dibekukan: kedua backup harus tetap mendapat nama berbeda.
	svc.now = func() time.Time { return time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) }

	a, err := svc.Create(context.Background(), KindDatabase)
	if err != nil {
		t.Fatalf("backup pertama: %v", err)
	}
	b, err := svc.Create(context.Background(), KindDatabase)
	if err != nil {
		t.Fatalf("backup kedua: %v", err)
	}
	if a.Filename == b.Filename {
		t.Fatalf("nama sama: %s", a.Filename)
	}
	if _, err := os.Stat(svc.Path(b)); err != nil {
		t.Errorf("arsip kedua tidak ada: %v", err)
	}
}

func TestBarisRunningDitandaiSaatMulai(t *testing.T) {
	svc, db, _ := siapkan(t)
	// Baris yang tertinggal dari daemon yang mati di tengah backup.
	if _, err := db.Exec(
		`INSERT INTO backups (id, kind, filename, status, created_at) VALUES ('uji-macet','database','x.db','running',1)`,
	); err != nil {
		t.Fatal(err)
	}

	NewService(db, t.TempDir()) // konstruktor baru harus menandainya gagal

	var status, pesan string
	if err := db.QueryRow(`SELECT status, error FROM backups WHERE id = 'uji-macet'`).Scan(&status, &pesan); err != nil {
		t.Fatal(err)
	}
	if status != StatusFailed {
		t.Errorf("status: %s, mau failed", status)
	}
	if pesan == "" {
		t.Error("pesan error kosong")
	}
	_ = svc
}

func TestFolderTakBisaDitulisGagalCepat(t *testing.T) {
	svc, _, dir := siapkan(t)
	// Folder backups dibuat lalu dicabut izin tulisnya.
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "backups"), 0o500); err != nil {
		t.Skipf("chmod tidak berlaku: %v", err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "backups"), 0o700) })

	mulai := time.Now()
	_, err := svc.Create(context.Background(), KindDatabase)
	if err == nil {
		t.Fatal("mau error saat folder tidak bisa ditulis")
	}
	if lama := time.Since(mulai); lama > 2*time.Second {
		t.Errorf("kegagalan terlalu lama: %v", lama)
	}
	if !strings.Contains(err.Error(), "not writable") {
		t.Errorf("pesan kurang jelas: %v", err)
	}
}
