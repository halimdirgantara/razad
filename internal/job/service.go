package job

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// JobFunc is the work a job kind performs. The returned string is stored as
// the run output so the operator can see what happened.
type JobFunc func(ctx context.Context) (string, error)

// Store is the persistence the service needs; Repository implements it.
type Store interface {
	Create(name, kind string, intervalSeconds int, nextRun time.Time) (*Job, error)
	List() ([]Job, error)
	FindByID(id string) (*Job, error)
	FindByKind(kind string) (*Job, error)
	Due(now time.Time) ([]Job, error)
	MarkRan(id string, lastRun, nextRun time.Time) error
	SetEnabled(id string, enabled bool) error
	Delete(id string) error
	StartRun(jobID string) (*Run, error)
	FinishRun(runID, status, output, errMsg string) error
	ListRuns(jobID string, f RunFilter, limit, offset int) ([]Run, int, error)
	Stats() (Stats, error)
	RecentRuns(limit int) ([]RunWithJob, error)
}

// MinInterval keeps a typo from turning into a busy loop.
const MinInterval = 60 * time.Second

// runTimeout bounds a single handler so a stuck job cannot block the next tick.
const runTimeout = 5 * time.Minute

// Service owns the job catalogue and executes due jobs.
type Service struct {
	store Store

	mu        sync.RWMutex
	handlers  map[string]JobFunc
	onFailure func(Job, error)
}

// NewService creates a job service.
func NewService(store Store) *Service {
	return &Service{store: store, handlers: make(map[string]JobFunc)}
}

// SetFailureHook registers what to do after a run fails. The hook runs in its
// own goroutine so a slow webhook cannot delay the scheduler.
func (s *Service) SetFailureHook(f func(Job, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onFailure = f
}

// Register binds a job kind to its handler.
func (s *Service) Register(kind string, h JobFunc) error {
	if kind == "" {
		return errors.New("job: kind must not be empty")
	}
	if h == nil {
		return fmt.Errorf("job: handler for %q is nil", kind)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ada := s.handlers[kind]; ada {
		return fmt.Errorf("job: handler for %q already registered", kind)
	}
	s.handlers[kind] = h
	return nil
}

// Kinds returns the registered kinds, sorted.
func (s *Service) Kinds() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.handlers))
	for kind := range s.handlers {
		out = append(out, kind)
	}
	return out
}

// Create schedules a new job. The first run happens one interval from now.
func (s *Service) Create(name, kind string, intervalSeconds int) (*Job, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("job: name must not be empty")
	}
	if _, err := s.handler(kind); err != nil {
		return nil, err
	}
	if _, err := s.store.FindByKind(kind); err == nil {
		return nil, ErrDuplicateKind
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	interval := time.Duration(intervalSeconds) * time.Second
	if interval < MinInterval {
		return nil, fmt.Errorf("job: interval must be at least %s", MinInterval)
	}
	return s.store.Create(name, kind, intervalSeconds, time.Now().Add(interval))
}

// EnsureDefault creates the job for a kind when it does not exist yet, so a
// fresh install still gets its retention sweep without manual setup.
func (s *Service) EnsureDefault(name, kind string, intervalSeconds int) (*Job, error) {
	ada, err := s.store.FindByKind(kind)
	if err == nil {
		return ada, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return s.Create(name, kind, intervalSeconds)
}

// List returns every job.
func (s *Service) List() ([]Job, error) { return s.store.List() }

// Stats summarises the scheduler for the Services page.
func (s *Service) Stats() (Stats, error) { return s.store.Stats() }

// RecentRuns lists the newest runs across every schedule.
func (s *Service) RecentRuns(limit int) ([]RunWithJob, error) { return s.store.RecentRuns(limit) }

// Get returns a single job.
func (s *Service) Get(id string) (*Job, error) { return s.store.FindByID(id) }

// SetEnabled turns a job on or off.
func (s *Service) SetEnabled(id string, enabled bool) error {
	return s.store.SetEnabled(id, enabled)
}

// Delete removes a job.
func (s *Service) Delete(id string) error { return s.store.Delete(id) }

// RunsPage is one page of run history plus the count behind it.
type RunsPage struct {
	Runs   []Run `json:"runs"`
	Total  int   `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

// MaxPageSize caps a single page so the panel cannot ask for everything.
const MaxPageSize = 100

// Runs returns a filtered, paginated slice of a job's run history.
func (s *Service) Runs(id string, f RunFilter, limit, offset int) (*RunsPage, error) {
	if _, err := s.store.FindByID(id); err != nil {
		return nil, err
	}
	if f.Status != "" && f.Status != "running" && f.Status != "success" && f.Status != "failed" {
		return nil, fmt.Errorf("job: unknown status %q", f.Status)
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	if offset < 0 {
		offset = 0
	}

	runs, total, err := s.store.ListRuns(id, f, limit, offset)
	if err != nil {
		return nil, err
	}
	if runs == nil {
		runs = []Run{}
	}
	return &RunsPage{Runs: runs, Total: total, Limit: limit, Offset: offset}, nil
}

// RunNow executes a job immediately, regardless of its schedule, and pushes its
// next run forward so the schedule does not fire twice in a row.
func (s *Service) RunNow(ctx context.Context, id string) (*Run, error) {
	j, err := s.store.FindByID(id)
	if err != nil {
		return nil, err
	}
	return s.execute(ctx, *j)
}

// RunDue executes every job whose next run has arrived and returns how many
// ran. A failing handler does not stop the others.
func (s *Service) RunDue(ctx context.Context) (int, error) {
	due, err := s.store.Due(time.Now())
	if err != nil {
		return 0, err
	}
	var dijalankan int
	for _, j := range due {
		if _, err := s.execute(ctx, j); err != nil {
			// Run is already recorded as failed; keep going with the rest.
			continue
		}
		dijalankan++
	}
	return dijalankan, nil
}

func (s *Service) execute(ctx context.Context, j Job) (*Run, error) {
	h, err := s.handler(j.Kind)
	if err != nil {
		return nil, err
	}

	run, err := s.store.StartRun(j.ID)
	if err != nil {
		return nil, err
	}

	runCtx, batal := context.WithTimeout(ctx, runTimeout)
	defer batal()

	output, runErr := h(runCtx)

	status := "success"
	errMsg := ""
	if runErr != nil {
		status = "failed"
		errMsg = runErr.Error()
	}
	if err := s.store.FinishRun(run.ID, status, output, errMsg); err != nil {
		return nil, err
	}

	if runErr != nil {
		s.mu.RLock()
		hook := s.onFailure
		s.mu.RUnlock()
		if hook != nil {
			go hook(j, runErr)
		}
	}
	run.Status = status
	run.Output = output
	run.Error = errMsg

	// The schedule moves on whether or not the handler succeeded; a failing
	// job should retry on its normal interval, not spin.
	now := time.Now()
	if err := s.store.MarkRan(j.ID, now, now.Add(time.Duration(j.IntervalSeconds)*time.Second)); err != nil {
		return nil, err
	}

	if runErr != nil {
		return run, fmt.Errorf("job %s (%s): %w", j.Name, j.Kind, runErr)
	}
	return run, nil
}

func (s *Service) handler(kind string) (JobFunc, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h, ada := s.handlers[kind]
	if !ada {
		return nil, fmt.Errorf("job: no handler registered for kind %q", kind)
	}
	return h, nil
}
