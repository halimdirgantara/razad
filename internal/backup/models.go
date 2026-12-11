package backup

import "time"

// Kinds of backup the daemon knows how to take.
const (
	KindDatabase = "database"
	KindData     = "data"
)

// Status values stored with a backup row.
const (
	StatusRunning = "running"
	StatusSuccess = "success"
	StatusFailed  = "failed"
)

// Backup is one archive on disk plus its bookkeeping row.
type Backup struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Filename   string     `json:"filename"`
	SizeBytes  int64      `json:"size_bytes"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Error      string     `json:"error,omitempty"`
}
