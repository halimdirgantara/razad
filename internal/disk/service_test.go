package disk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKlasifikasi(t *testing.T) {
	kasus := []struct {
		persen float64
		warn   float64
		crit   float64
		mau    string
	}{
		{0, 80, 90, LevelOK},
		{79.9, 80, 90, LevelOK},
		{80, 80, 90, LevelWarn},
		{89.9, 80, 90, LevelWarn},
		{90, 80, 90, LevelCrit},
		{99.9, 80, 90, LevelCrit},
	}
	for _, k := range kasus {
		if dapat := klasifikasi(k.persen, k.warn, k.crit); dapat != k.mau {
			t.Errorf("%.1f%% (warn %.0f, crit %.0f): dapat %q, mau %q", k.persen, k.warn, k.crit, dapat, k.mau)
		}
	}
}

func TestUkuranDirektori(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.log"), make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backups", "b.db"), make([]byte, 200), 0o600); err != nil {
		t.Fatal(err)
	}

	if dapat := ukuranDirektori(dir); dapat != 300 {
		t.Errorf("ukuran dir: %d", dapat)
	}
	if dapat := ukuranDirektori(filepath.Join(dir, "backups")); dapat != 200 {
		t.Errorf("ukuran backups: %d", dapat)
	}
	if dapat := ukuranDirektori(filepath.Join(dir, "tidak-ada")); dapat != 0 {
		t.Errorf("direktori hilang harus 0, dapat %d", dapat)
	}
	if dapat := ukuranBerkas(filepath.Join(dir, "tidak-ada")); dapat != 0 {
		t.Errorf("berkas hilang harus 0, dapat %d", dapat)
	}
}

func TestUsageMembacaVolume(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "razad.db"), make([]byte, 50), 0o600); err != nil {
		t.Fatal(err)
	}

	// Ambang dibuat sangat tinggi supaya level pasti ok pada volume nyata.
	svc := NewService(dir, 99.5, 99.9)
	u, err := svc.Usage()
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if u.TotalBytes == 0 {
		t.Fatal("total nol")
	}
	if u.UsedBytes+u.FreeBytes != u.TotalBytes {
		t.Errorf("used+free != total: %d+%d != %d", u.UsedBytes, u.FreeBytes, u.TotalBytes)
	}
	if u.Percent <= 0 || u.Percent >= 100 {
		t.Errorf("persen aneh: %v", u.Percent)
	}
	if u.Level != klasifikasi(u.Percent, u.WarnPercent, u.CritPercent) {
		t.Errorf("level %q tidak cocok dengan persen %v", u.Level, u.Percent)
	}
	if u.DatabaseSize != 50 {
		t.Errorf("ukuran database: %d", u.DatabaseSize)
	}
	if u.Path != dir {
		t.Errorf("path: %q", u.Path)
	}
}

func TestUsageDirektoriHilang(t *testing.T) {
	svc := NewService(filepath.Join(t.TempDir(), "belum-ada"), 80, 90)
	if _, err := svc.Usage(); err == nil {
		t.Fatal("direktori yang tidak ada harus error, bukan menebak")
	}
}
