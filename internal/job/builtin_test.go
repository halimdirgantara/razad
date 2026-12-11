package job

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetentionHapusBerkasLama(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "logs", "app-1")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	lama := filepath.Join(appDir, "lama.log")
	baru := filepath.Join(appDir, "baru.log")
	for _, f := range []string{lama, baru} {
		if err := os.WriteFile(f, []byte("log\n"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	tua := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(lama, tua, tua); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	out, err := RetentionHandler(root, 24*time.Hour)(context.Background())
	if err != nil {
		t.Fatalf("retention: %v", err)
	}
	if _, err := os.Stat(lama); !os.IsNotExist(err) {
		t.Error("berkas lama masih ada")
	}
	if _, err := os.Stat(baru); err != nil {
		t.Errorf("berkas baru ikut terhapus: %v", err)
	}
	if !strings.Contains(out, "1 berkas") {
		t.Errorf("ringkasan: %q", out)
	}
}

func TestRetentionDirektoriKosongBukanError(t *testing.T) {
	out, err := RetentionHandler(filepath.Join(t.TempDir(), "tidak-ada"), time.Hour)(context.Background())
	if err != nil {
		t.Fatalf("mau diam saja, dapat: %v", err)
	}
	if !strings.Contains(out, "0 berkas") {
		t.Errorf("ringkasan: %q", out)
	}
}

func TestCertificateCheckMenandaiYangHabis(t *testing.T) {
	segera := time.Now().Add(10 * 24 * time.Hour)
	lama := time.Now().Add(200 * 24 * time.Hour)
	daftar := func() ([]CertExpiry, error) {
		return []CertExpiry{
			{CommonName: "segera.example", ExpiresAt: &segera},
			{CommonName: "aman.example", ExpiresAt: &lama},
			{CommonName: "tanpa-tanggal.example"},
		}, nil
	}

	out, err := CertificateCheckHandler(daftar, 30*24*time.Hour)(context.Background())
	if err != nil {
		t.Fatalf("cert check: %v", err)
	}
	if !strings.Contains(out, "segera.example") {
		t.Errorf("sertifikat yang segera habis tidak disebut: %q", out)
	}
	if strings.Contains(out, "aman.example") {
		t.Errorf("sertifikat aman tidak boleh disebut: %q", out)
	}
}

func TestCertificateCheckTanpaTemuan(t *testing.T) {
	daftar := func() ([]CertExpiry, error) { return nil, nil }
	out, err := CertificateCheckHandler(daftar, 30*24*time.Hour)(context.Background())
	if err != nil {
		t.Fatalf("cert check: %v", err)
	}
	if !strings.Contains(out, "tidak ada") {
		t.Errorf("ringkasan: %q", out)
	}
}
