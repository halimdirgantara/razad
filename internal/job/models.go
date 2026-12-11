package job

import "time"

// Job is a scheduled unit of work. Each kind maps to a handler registered by
// the daemon; the row only says what to run and when.
type Job struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Kind            string     `json:"kind"`
	IntervalSeconds int        `json:"interval_seconds"`
	Enabled         bool       `json:"enabled"`
	LastRunAt       *time.Time `json:"last_run_at,omitempty"`
	NextRunAt       time.Time  `json:"next_run_at"`
	CreatedAt       time.Time  `json:"created_at"`
}

// Run is one execution of a job.
type Run struct {
	ID         string     `json:"id"`
	JobID      string     `json:"job_id"`
	Status     string     `json:"status"` // running, success, failed
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Output     string     `json:"output,omitempty"`
	Error      string     `json:"error,omitempty"`
}
