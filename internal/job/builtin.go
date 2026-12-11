package job

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// RetentionHandler deletes log files older than maxAge under dir and reports
// what it removed. Missing directory is not an error: a fresh install simply
// has nothing to sweep yet.
func RetentionHandler(dir string, maxAge time.Duration) JobFunc {
	return func(ctx context.Context) (string, error) {
		batas := time.Now().Add(-maxAge)

		var dihapus int
		var byteDibebaskan int64
		var gagal []string

		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				gagal = append(gagal, filepath.Base(path))
				return nil
			}
			if info.ModTime().After(batas) {
				return nil
			}
			if err := os.Remove(path); err != nil {
				gagal = append(gagal, filepath.Base(path))
				return nil
			}
			dihapus++
			byteDibebaskan += info.Size()
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("job: retention walk: %w", err)
		}

		hapusDirKosong(dir)

		ringkasan := fmt.Sprintf("%d berkas log lebih tua dari %s dihapus, %.1f MB dibebaskan",
			dihapus, durasiRapi(maxAge), float64(byteDibebaskan)/(1024*1024))
		if len(gagal) > 0 {
			ringkasan += fmt.Sprintf("; %d berkas gagal dihapus (%s)",
				len(gagal), strings.Join(gagal[:min(len(gagal), 5)], ", "))
		}
		return ringkasan, nil
	}
}

// hapusDirKosong membuang subdirektori kosong di bawah root, menyisakan root.
func hapusDirKosong(root string) {
	var kandidat []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == root {
			return nil
		}
		kandidat = append(kandidat, path)
		return nil
	})
	// Terdalam dulu supaya induk yang jadi kosong ikut terhapus.
	sort.Slice(kandidat, func(i, j int) bool { return len(kandidat[i]) > len(kandidat[j]) })
	for _, dir := range kandidat {
		_ = os.Remove(dir) // gagal kalau masih berisi, dan itu memang benar
	}
}

// CertExpiry is the minimum a certificate needs to expose for the check.
type CertExpiry struct {
	CommonName string
	Status     string
	ExpiresAt  *time.Time
}

// CertificateCheckHandler reports certificates that expire within the window.
// It deliberately does not renew by itself: renewal still needs a decision and
// certbot has to run on the node, so the job surfaces the list instead.
func CertificateCheckHandler(daftar func() ([]CertExpiry, error), within time.Duration) JobFunc {
	return func(ctx context.Context) (string, error) {
		certs, err := daftar()
		if err != nil {
			return "", fmt.Errorf("job: certificate list: %w", err)
		}

		batas := time.Now().Add(within)
		var segera []string
		for _, c := range certs {
			if c.ExpiresAt == nil {
				continue
			}
			if c.ExpiresAt.Before(batas) {
				segera = append(segera, fmt.Sprintf("%s (habis %s)", c.CommonName, c.ExpiresAt.Format("2006-01-02")))
			}
		}

		if len(segera) == 0 {
			return fmt.Sprintf("%d sertifikat diperiksa, tidak ada yang habis dalam %s", len(certs), durasiRapi(within)), nil
		}
		sort.Strings(segera)
		return fmt.Sprintf("%d sertifikat habis dalam %s: %s", len(segera), durasiRapi(within), strings.Join(segera, ", ")), nil
	}
}

// durasiRapi menulis rentang waktu seperti "14 hari" alih-alih "336h0m0s".
func durasiRapi(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%d hari", int(d/(24*time.Hour)))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%d jam", int(d/time.Hour))
	}
	return d.String()
}
