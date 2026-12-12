package job

import (
	"context"
	"log/slog"
	"time"
)

// TickInterval is how often the scheduler looks for due jobs.
const TickInterval = 30 * time.Second

// Scheduler ticks the job service. It is intentionally dumb: the service owns
// due-time decisions so tests do not need a clock.
type Scheduler struct {
	svc    *Service
	every  time.Duration
	logger *slog.Logger
	stop   chan struct{}
	done   chan struct{}
}

// NewScheduler builds a scheduler that checks for due jobs every interval.
func NewScheduler(svc *Service, every time.Duration, logger *slog.Logger) *Scheduler {
	if every <= 0 {
		every = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{svc: svc, every: every, logger: logger}
}

// Start runs the loop in a goroutine until the context is cancelled or Stop is
// called.
func (s *Scheduler) Start(ctx context.Context) {
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	go s.loop(ctx)
}

// Stop waits for the loop to finish.
func (s *Scheduler) Stop() {
	if s.stop == nil {
		return
	}
	close(s.stop)
	<-s.done
	s.stop = nil
}

func (s *Scheduler) loop(ctx context.Context) {
	defer close(s.done)

	ticker := time.NewTicker(s.every)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-ticker.C:
			if n, err := s.svc.RunDue(ctx); err != nil {
				s.logger.Error("scheduler: run due jobs", "error", err)
			} else if n > 0 {
				s.logger.Info("scheduler: jobs executed", "count", n)
			}
		}
	}
}
