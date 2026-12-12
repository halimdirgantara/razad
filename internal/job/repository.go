package job

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound is returned when a job or run does not exist.
var ErrNotFound = errors.New("job: not found")

// ErrDuplicateKind is returned when a second job is created for a kind that
// already has one; the scheduler keeps one schedule per kind.
var ErrDuplicateKind = errors.New("job: a job for this kind already exists")

// Repository persists jobs and their runs.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a job repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const jobColumns = `id, name, kind, interval_seconds, enabled, last_run_at, next_run_at, created_at`

// Create inserts a new job scheduled for the given time.
func (r *Repository) Create(name, kind string, intervalSeconds int, nextRun time.Time) (*Job, error) {
	j := &Job{}
	var lastRun sql.NullInt64
	var nextRunUnix, createdUnix int64
	var enabled int
	err := r.db.QueryRow(
		`INSERT INTO background_jobs (id, name, kind, interval_seconds, enabled, next_run_at, created_at)
		 VALUES (lower(hex(randomblob(16))), ?, ?, ?, 1, ?, ?)
		 RETURNING `+jobColumns,
		name, kind, intervalSeconds, nextRun.Unix(), time.Now().Unix(),
	).Scan(&j.ID, &j.Name, &j.Kind, &j.IntervalSeconds, &enabled, &lastRun, &nextRunUnix, &createdUnix)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return nil, ErrDuplicateKind
		}
		return nil, fmt.Errorf("job: create: %w", err)
	}
	j.Enabled = enabled == 1
	j.NextRunAt = time.Unix(nextRunUnix, 0).UTC()
	j.CreatedAt = time.Unix(createdUnix, 0).UTC()
	if lastRun.Valid {
		t := time.Unix(lastRun.Int64, 0).UTC()
		j.LastRunAt = &t
	}
	return j, nil
}

// List returns every job ordered by name.
func (r *Repository) List() ([]Job, error) {
	rows, err := r.db.Query(`SELECT ` + jobColumns + ` FROM background_jobs ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("job: list: %w", err)
	}
	defer rows.Close()

	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// FindByID returns a single job.
func (r *Repository) FindByID(id string) (*Job, error) {
	row := r.db.QueryRow(`SELECT `+jobColumns+` FROM background_jobs WHERE id = ?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// FindByKind returns the job registered for a kind, if any.
func (r *Repository) FindByKind(kind string) (*Job, error) {
	row := r.db.QueryRow(`SELECT `+jobColumns+` FROM background_jobs WHERE kind = ?`, kind)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// Due returns enabled jobs whose next run is at or before now.
func (r *Repository) Due(now time.Time) ([]Job, error) {
	rows, err := r.db.Query(
		`SELECT `+jobColumns+` FROM background_jobs
		 WHERE enabled = 1 AND next_run_at <= ? ORDER BY next_run_at`,
		now.Unix(),
	)
	if err != nil {
		return nil, fmt.Errorf("job: due: %w", err)
	}
	defer rows.Close()

	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// MarkRan records the last run and the next scheduled time.
func (r *Repository) MarkRan(id string, lastRun, nextRun time.Time) error {
	_, err := r.db.Exec(
		`UPDATE background_jobs SET last_run_at = ?, next_run_at = ? WHERE id = ?`,
		lastRun.Unix(), nextRun.Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("job: mark ran: %w", err)
	}
	return nil
}

// SetEnabled turns a job on or off.
func (r *Repository) SetEnabled(id string, enabled bool) error {
	var flag int
	if enabled {
		flag = 1
	}
	res, err := r.db.Exec(`UPDATE background_jobs SET enabled = ? WHERE id = ?`, flag, id)
	if err != nil {
		return fmt.Errorf("job: set enabled: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a job and, through the foreign key, its runs.
func (r *Repository) Delete(id string) error {
	res, err := r.db.Exec(`DELETE FROM background_jobs WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("job: delete: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// StartRun opens a run row in the running state.
func (r *Repository) StartRun(jobID string) (*Run, error) {
	run := &Run{}
	var startedUnix int64
	err := r.db.QueryRow(
		`INSERT INTO job_runs (id, job_id, status, started_at)
		 VALUES (lower(hex(randomblob(16))), ?, 'running', ?)
		 RETURNING id, job_id, status, started_at`,
		jobID, time.Now().Unix(),
	).Scan(&run.ID, &run.JobID, &run.Status, &startedUnix)
	if err != nil {
		return nil, fmt.Errorf("job: start run: %w", err)
	}
	run.StartedAt = time.Unix(startedUnix, 0).UTC()
	return run, nil
}

// FinishRun closes a run with its outcome.
func (r *Repository) FinishRun(runID, status, output, errMsg string) error {
	_, err := r.db.Exec(
		`UPDATE job_runs SET status = ?, output = ?, error = ?, finished_at = ? WHERE id = ?`,
		status, output, errMsg, time.Now().Unix(), runID,
	)
	if err != nil {
		return fmt.Errorf("job: finish run: %w", err)
	}
	return nil
}

// RunFilter narrows a run history query. Zero values mean "no filter".
type RunFilter struct {
	Status string    // running, success, failed
	Since  time.Time // only runs started at or after this time
}

// ListRuns returns one page of runs for a job plus the total that matches the
// filter, so the caller can render "11-20 of 63" without a second round trip.
func (r *Repository) ListRuns(jobID string, f RunFilter, limit, offset int) ([]Run, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	where := "job_id = ?"
	args := []any{jobID}
	if f.Status != "" {
		where += " AND status = ?"
		args = append(args, f.Status)
	}
	if !f.Since.IsZero() {
		where += " AND started_at >= ?"
		args = append(args, f.Since.Unix())
	}

	var total int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM job_runs WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("job: count runs: %w", err)
	}

	rows, err := r.db.Query(
		`SELECT id, job_id, status, started_at, finished_at, output, error
		 FROM job_runs WHERE `+where+` ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("job: list runs: %w", err)
	}
	defer rows.Close()

	var out []Run
	for rows.Next() {
		var run Run
		var startedUnix int64
		var finished sql.NullInt64
		var output, errMsg sql.NullString
		if err := rows.Scan(&run.ID, &run.JobID, &run.Status, &startedUnix, &finished, &output, &errMsg); err != nil {
			return nil, 0, fmt.Errorf("job: scan run: %w", err)
		}
		run.StartedAt = time.Unix(startedUnix, 0).UTC()
		if finished.Valid {
			t := time.Unix(finished.Int64, 0).UTC()
			run.FinishedAt = &t
		}
		run.Output = output.String
		run.Error = errMsg.String
		out = append(out, run)
	}
	return out, total, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (*Job, error) {
	j := &Job{}
	var enabled int
	var lastRun sql.NullInt64
	var nextRun, created int64
	if err := row.Scan(&j.ID, &j.Name, &j.Kind, &j.IntervalSeconds, &enabled, &lastRun, &nextRun, &created); err != nil {
		return nil, err
	}
	j.Enabled = enabled == 1
	j.NextRunAt = time.Unix(nextRun, 0).UTC()
	j.CreatedAt = time.Unix(created, 0).UTC()
	if lastRun.Valid {
		t := time.Unix(lastRun.Int64, 0).UTC()
		j.LastRunAt = &t
	}
	return j, nil
}

// Stats summarises the scheduler in one query: how many schedules exist, how
// many are enabled, when the next one is due, and when something last ran.
type Stats struct {
	Total   int
	Enabled int
	NextDue *time.Time
	LastRun *time.Time
}

// Stats reads the scheduler summary.
func (r *Repository) Stats() (Stats, error) {
	var st Stats
	var next, last sql.NullInt64

	err := r.db.QueryRow(
		`SELECT COUNT(*),
		        COALESCE(SUM(enabled), 0),
		        MIN(CASE WHEN enabled = 1 THEN next_run_at END),
		        MAX(last_run_at)
		 FROM background_jobs`).Scan(&st.Total, &st.Enabled, &next, &last)
	if err != nil {
		return st, fmt.Errorf("job: stats: %w", err)
	}
	if next.Valid {
		t := time.Unix(next.Int64, 0).UTC()
		st.NextDue = &t
	}
	if last.Valid {
		t := time.Unix(last.Int64, 0).UTC()
		st.LastRun = &t
	}
	return st, nil
}

// RunWithJob is a run together with the schedule it belongs to, so a
// cross-job feed can say which kind ran without a second query per row.
type RunWithJob struct {
	Run
	JobKind string
	JobName string
}

// RecentRuns returns the newest runs across every schedule.
func (r *Repository) RecentRuns(limit int) ([]RunWithJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.Query(
		`SELECT r.id, r.job_id, r.status, r.started_at, r.finished_at,
		        COALESCE(r.output, ''), COALESCE(r.error, ''), j.kind, j.name
		 FROM job_runs r
		 JOIN background_jobs j ON j.id = r.job_id
		 ORDER BY r.started_at DESC, r.id DESC
		 LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("job: recent runs: %w", err)
	}
	defer rows.Close()

	hasil := make([]RunWithJob, 0, limit)
	for rows.Next() {
		var run RunWithJob
		var mulai int64
		var selesai sql.NullInt64
		if err := rows.Scan(&run.ID, &run.JobID, &run.Status, &mulai, &selesai,
			&run.Output, &run.Error, &run.JobKind, &run.JobName); err != nil {
			return nil, fmt.Errorf("job: scan recent run: %w", err)
		}
		run.StartedAt = time.Unix(mulai, 0).UTC()
		if selesai.Valid {
			t := time.Unix(selesai.Int64, 0).UTC()
			run.FinishedAt = &t
		}
		hasil = append(hasil, run)
	}
	return hasil, rows.Err()
}
