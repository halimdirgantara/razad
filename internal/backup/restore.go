package backup

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Restore replaces the database (or the data directory) from an archive. It
// works on files, so it is meant for the CLI while the daemon is stopped; the
// current database is always copied aside first so a wrong archive can be
// undone by hand.
func (s *Service) Restore(arsip string) (string, error) {
	sumber, err := filepath.Abs(arsip)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(sumber)
	if err != nil {
		return "", fmt.Errorf("backup: archive: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("backup: %s is a directory, not an archive", arsip)
	}

	switch {
	case strings.HasSuffix(sumber, ".db"):
		if err := periksaSQLite(sumber); err != nil {
			return "", err
		}
		salinan, err := s.salinDatabaseSaatIni()
		if err != nil {
			return "", err
		}
		if err := salinBerkas(sumber, filepath.Join(s.dataDir, "razad.db")); err != nil {
			return "", err
		}
		return fmt.Sprintf("database dipulihkan dari %s; salinan sebelumnya: %s", filepath.Base(sumber), filepath.Base(salinan)), nil

	case strings.HasSuffix(sumber, ".tar.gz") || strings.HasSuffix(sumber, ".tgz"):
		tmp, err := os.MkdirTemp("", "razad-restore-*")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		if err := ekstrak(sumber, tmp); err != nil {
			return "", err
		}
		if _, err := os.Stat(filepath.Join(tmp, "razad.db")); err != nil {
			return "", fmt.Errorf("backup: archive has no razad.db at its root")
		}
		if err := periksaSQLite(filepath.Join(tmp, "razad.db")); err != nil {
			return "", err
		}
		salinan, err := s.salinDatabaseSaatIni()
		if err != nil {
			return "", err
		}
		if err := salinPohonAman(tmp, s.dataDir); err != nil {
			return "", fmt.Errorf("backup: extract into data dir: %w", err)
		}
		return fmt.Sprintf("data dipulihkan dari %s; salinan database sebelumnya: %s", filepath.Base(sumber), filepath.Base(salinan)), nil

	default:
		return "", fmt.Errorf("backup: unknown archive type %s (want .db or .tar.gz)", filepath.Base(sumber))
	}
}

func (s *Service) salinDatabaseSaatIni() (string, error) {
	asal := filepath.Join(s.dataDir, "razad.db")
	if _, err := os.Stat(asal); err != nil {
		return "", fmt.Errorf("backup: no database to protect at %s", asal)
	}
	tujuan := asal + ".pre-restore-" + time.Now().UTC().Format("20060102-150405")
	if err := salinBerkas(asal, tujuan); err != nil {
		return "", err
	}
	return tujuan, nil
}

func periksaSQLite(path string) error {
	db, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		return fmt.Errorf("backup: open archive: %w", err)
	}
	defer db.Close()

	var hasil string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&hasil); err != nil {
		return fmt.Errorf("backup: %s is not a readable SQLite database: %w", filepath.Base(path), err)
	}
	if hasil != "ok" {
		return fmt.Errorf("backup: integrity check on %s: %s", filepath.Base(path), hasil)
	}
	return nil
}

func salinBerkas(asal, tujuan string) error {
	src, err := os.Open(asal)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(tujuan, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

func ekstrak(arsip, tujuan string) error {
	f, err := os.Open(arsip)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("backup: %s is not gzip: %w", filepath.Base(arsip), err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// Tolak path yang keluar dari direktori tujuan.
		bersih := filepath.Clean(hdr.Name)
		if strings.HasPrefix(bersih, "..") || filepath.IsAbs(bersih) {
			return fmt.Errorf("backup: archive entry escapes target: %s", hdr.Name)
		}
		target := filepath.Join(tujuan, bersih)

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
	}
}

// salinPohonAman copies a tree without following symlinks in either direction.
// os.Root confines every name to its directory, so a pre-planted symlink in the
// live data directory cannot redirect the restore outside it.
func salinPohonAman(sumber, tujuan string) error {
	src, err := os.OpenRoot(sumber)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(tujuan)
	if err != nil {
		return err
	}
	defer dst.Close()

	return fs.WalkDir(src.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("backup: refusing symlink %s in the archive", name)
		}
		if d.IsDir() {
			if err := dst.Mkdir(name, 0o755); err != nil && !os.IsExist(err) {
				return err
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("backup: refusing non-regular entry %s", name)
		}
		in, err := src.Open(name)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := dst.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
