package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultKeep is how many backups stay on disk when retention trims old ones.
const DefaultKeep = 7

// Service takes, lists, and removes backups of the daemon database and data
// directory. Restore is deliberately offline: it is a CLI path, not an HTTP
// endpoint, because swapping the database under a running daemon is unsafe.
type Service struct {
	db      *sql.DB
	repo    *Repository
	dataDir string
	dir     string
	keep    int
	now     func() time.Time
}

// NewService wires the service to the daemon database and its data directory.
func NewService(db *sql.DB, dataDir string) *Service {
	svc := &Service{
		db:      db,
		repo:    NewRepository(db),
		dataDir: dataDir,
		dir:     filepath.Join(dataDir, "backups"),
		keep:    DefaultKeep,
		now:     time.Now,
	}
	if db != nil {
		if n, err := svc.repo.MarkInterrupted(time.Now()); err != nil {
			slog.Warn("backup: cannot clear interrupted rows", "error", err)
		} else if n > 0 {
			slog.Warn("backup: marked interrupted backups as failed", "count", n)
		}
	}
	return svc
}

// Dir is where archives are written.
func (s *Service) Dir() string { return s.dir }

// List returns the newest backups first.
func (s *Service) List(limit int) ([]Backup, error) { return s.repo.List(limit) }

// Create takes a backup of the given kind and applies retention afterwards.
// The context bounds both the SQLite snapshot and the directory walk, so a
// caller that gives up does not leave the daemon working on a dead request.
func (s *Service) Create(ctx context.Context, kind string) (*Backup, error) {
	if kind != KindDatabase && kind != KindData {
		return nil, fmt.Errorf("backup: unknown kind %q", kind)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("backup: create dir: %w", err)
	}
	// Tanpa preflight, folder tanpa izin tulis membuat VACUUM INTO menggantung
	// lama alih-alih gagal cepat dengan pesan yang jelas.
	cek, err := os.CreateTemp(s.dir, ".cek-*")
	if err != nil {
		return nil, fmt.Errorf("backup: directory %s is not writable: %w", s.dir, err)
	}
	cek.Close()
	os.Remove(cek.Name())

	stamp := s.now().UTC().Format("20060102-150405")
	akhiran := ".db"
	if kind == KindData {
		akhiran = "-data.tar.gz"
	}
	filename := namaUnik(s.dir, "razad-"+stamp, akhiran)
	tujuan := filepath.Join(s.dir, filename)

	id, err := s.repo.Create(kind, filename, s.now())
	if err != nil {
		return nil, err
	}

	var ukuran int64
	if kind == KindDatabase {
		ukuran, err = s.tulisDatabase(ctx, tujuan)
	} else {
		ukuran, err = s.tulisData(ctx, tujuan)
	}
	if err != nil {
		_ = os.Remove(tujuan)
		_ = s.repo.Finish(id, 0, StatusFailed, err.Error(), s.now())
		return nil, err
	}

	if err := s.repo.Finish(id, ukuran, StatusSuccess, "", s.now()); err != nil {
		return nil, err
	}
	s.prune()
	return s.repo.FindByID(id)
}

// Delete removes a backup row and its archive.
func (s *Service) Delete(id string) error {
	filename, err := s.repo.Delete(id)
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.dir, filename)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("backup: remove file: %w", err)
	}
	return nil
}

// Path returns the absolute archive path for a backup row.
func (s *Service) Path(b *Backup) string { return filepath.Join(s.dir, b.Filename) }

func (s *Service) prune() {
	dihapus, err := s.repo.Prune(s.keep)
	if err != nil {
		slog.Warn("backup: retention failed", "error", err)
		return
	}
	for _, f := range dihapus {
		if err := os.Remove(filepath.Join(s.dir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("backup: remove pruned file", "file", f, "error", err)
		}
	}
}

// tulisDatabase copies the live database through SQLite itself, so the archive
// is a consistent snapshot even while the daemon keeps writing.
func (s *Service) tulisDatabase(ctx context.Context, tujuan string) (int64, error) {
	if err := s.snapshotDB(ctx, tujuan); err != nil {
		return 0, err
	}
	// VACUUM INTO honours the umask; the database carries hashes and secrets.
	if err := os.Chmod(tujuan, 0o600); err != nil {
		return 0, err
	}
	info, err := os.Stat(tujuan)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (s *Service) snapshotDB(ctx context.Context, tujuan string) error {
	// VACUUM INTO needs a literal path; quote it for SQLite.
	literal := "'" + strings.ReplaceAll(tujuan, "'", "''") + "'"
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO "+literal); err != nil {
		return fmt.Errorf("backup: snapshot database: %w", err)
	}
	return nil
}

// tulisData archives the data directory while swapping the live database file
// for a consistent snapshot instead of copying it mid-write.
func (s *Service) tulisData(ctx context.Context, tujuan string) (int64, error) {
	tmp, err := os.MkdirTemp("", "razad-backup-*")
	if err != nil {
		return 0, fmt.Errorf("backup: temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)

	snapshot := filepath.Join(tmp, "razad.db")
	if err := s.snapshotDB(ctx, snapshot); err != nil {
		return 0, err
	}

	f, err := os.OpenFile(tujuan, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("backup: open archive: %w", err)
	}
	defer f.Close()

	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	if err := tambahKeArsip(tw, snapshot, "razad.db"); err != nil {
		return 0, err
	}

	err = filepath.WalkDir(s.dataDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cErr := ctx.Err(); cErr != nil {
			return cErr
		}
		if path == s.dataDir {
			return nil
		}
		rel, err := filepath.Rel(s.dataDir, path)
		if err != nil {
			return err
		}
		if rel == "backups" || rel == "razad.db" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(filepath.Base(rel), "razad.db.pre-restore-") {
			return nil
		}
		return tambahKeArsip(tw, path, filepath.ToSlash(rel))
	})

	if cerr := tw.Close(); err == nil {
		err = cerr
	}
	if cerr := gz.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, fmt.Errorf("backup: write archive: %w", err)
	}

	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func tambahKeArsip(tw *tar.Writer, path, nama string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = nama + "/"
		return tw.WriteHeader(hdr)
	}
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = nama
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}

// namaUnik menambahkan -2, -3, ... ketika dua backup jatuh pada detik yang
// sama, karena VACUUM INTO menolak menimpa berkas yang sudah ada.
func namaUnik(dir, dasar, akhiran string) string {
	nama := dasar + akhiran
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, nama)); errors.Is(err, os.ErrNotExist) {
			return nama
		}
		nama = fmt.Sprintf("%s-%d%s", dasar, i, akhiran)
	}
}
