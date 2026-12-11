package disk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Levels a usage check can report.
const (
	LevelOK   = "ok"
	LevelWarn = "warn"
	LevelCrit = "crit"
)

// Usage is one snapshot of the volume that holds the data directory, plus the
// size of the things this daemon is responsible for.
type Usage struct {
	Path         string    `json:"path"`
	Level        string    `json:"level"`
	Percent      float64   `json:"percent"`
	WarnPercent  float64   `json:"warn_percent"`
	CritPercent  float64   `json:"crit_percent"`
	TotalBytes   uint64    `json:"total_bytes"`
	UsedBytes    uint64    `json:"used_bytes"`
	FreeBytes    uint64    `json:"free_bytes"`
	DataDirBytes int64     `json:"data_dir_bytes"`
	BackupsBytes int64     `json:"backups_bytes"`
	DatabaseSize int64     `json:"database_bytes"`
	CheckedAt    time.Time `json:"checked_at"`
}

// Service reports disk capacity for the data directory.
type Service struct {
	dataDir string
	warn    float64
	crit    float64
	now     func() time.Time
}

// NewService builds a capacity reporter. Thresholds are percentages of the
// volume, not of the data directory.
func NewService(dataDir string, warnPercent, critPercent float64) *Service {
	return &Service{dataDir: dataDir, warn: warnPercent, crit: critPercent, now: time.Now}
}

// Usage reads the volume and sizes the daemon's own stores.
func (s *Service) Usage() (*Usage, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(s.dataDir, &stat); err != nil {
		return nil, errors.New("disk: cannot read filesystem statistics: " + err.Error())
	}

	total := stat.Blocks * uint64(stat.Bsize)
	free := stat.Bavail * uint64(stat.Bsize)
	used := total - free

	var persen float64
	if total > 0 {
		persen = float64(used) / float64(total) * 100
	}

	u := &Usage{
		Path:         s.dataDir,
		Level:        klasifikasi(persen, s.warn, s.crit),
		Percent:      bulatkan(persen),
		WarnPercent:  s.warn,
		CritPercent:  s.crit,
		TotalBytes:   total,
		UsedBytes:    used,
		FreeBytes:    free,
		DataDirBytes: ukuranDirektori(s.dataDir),
		BackupsBytes: ukuranDirektori(filepath.Join(s.dataDir, "backups")),
		DatabaseSize: ukuranBerkas(filepath.Join(s.dataDir, "razad.db")),
		CheckedAt:    s.now().UTC(),
	}
	return u, nil
}

// FormatBytes renders a size for logs and the panel.
func FormatBytes(n uint64) string {
	const (
		kb = 1024
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// klasifikasi memetakan persentase ke level; ambang batas ikut terpicu saat
// persis sama supaya operator tidak perlu menebak.
func klasifikasi(persen, warn, crit float64) string {
	switch {
	case persen >= crit:
		return LevelCrit
	case persen >= warn:
		return LevelWarn
	default:
		return LevelOK
	}
}

func bulatkan(p float64) float64 {
	return float64(int(p*10+0.5)) / 10
}

func ukuranBerkas(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// ukuranDirektori menjumlahkan ukuran berkas biasa; direktori yang belum ada
// dianggap kosong supaya instalasi baru tidak dianggap bermasalah.
func ukuranDirektori(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}
