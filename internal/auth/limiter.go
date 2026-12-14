package auth

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// DefaultMaxAttempts and DefaultWindow define the login throttle the daemon
// enforces. Exported so the Policies page states the real numbers instead of
// repeating them by hand.
const (
	DefaultMaxAttempts = 5
	DefaultWindow      = 5 * time.Minute
)

// Limiter throttles password guessing per client address and account. It is
// in-memory on purpose: one daemon owns the login endpoint, and a restart
// clearing the counters is acceptable.
type Limiter struct {
	mu        sync.Mutex
	percobaan map[string]*hitungan
	batas     int
	jendela   time.Duration
	now       func() time.Time
	path      string
}

type hitungan struct {
	gagal    int
	pertama  time.Time
	terakhir time.Time
}

// NewLimiter allows batas failures per jendela for one key.
func NewLimiter(batas int, jendela time.Duration) *Limiter {
	return &Limiter{
		percobaan: make(map[string]*hitungan),
		batas:     batas,
		jendela:   jendela,
		now:       time.Now,
	}
}

// NewFileLimiter persists counters to path so a restart does not clear the
// login throttle.
func NewFileLimiter(path string, batas int, jendela time.Duration) *Limiter {
	l := NewLimiter(batas, jendela)
	l.path = path
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &l.percobaan)
	}
	return l
}

// Allow reports whether a login attempt may proceed, and how long the caller
// should wait when it may not.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	h, ada := l.percobaan[key]
	if !ada {
		return true, 0
	}
	sekarang := l.now()
	if sekarang.Sub(h.pertama) >= l.jendela {
		delete(l.percobaan, key)
		return true, 0
	}
	if h.gagal < l.batas {
		return true, 0
	}
	return false, l.jendela - sekarang.Sub(h.pertama)
}

// Fail records a wrong password.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.percobaan) > 512 {
		l.mu.Unlock()
		l.prune()
		l.mu.Lock()
	}

	sekarang := l.now()
	h, ada := l.percobaan[key]
	if !ada || sekarang.Sub(h.pertama) >= l.jendela {
		l.percobaan[key] = &hitungan{gagal: 1, pertama: sekarang, terakhir: sekarang}
		l.persistLocked()
		return
	}
	h.gagal++
	h.terakhir = sekarang
	l.persistLocked()
}

// Reset forgets a key after a successful login.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.percobaan, key)
	l.persistLocked()
}

func (l *Limiter) persistLocked() {
	if l.path == "" {
		return
	}
	data, err := json.Marshal(l.percobaan)
	if err != nil {
		return
	}
	tmp := l.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, l.path)
	}
}

// Len reports how many keys are tracked, for tests and metrics.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.percobaan)
}

// prune membuang entri yang jendelanya sudah lewat supaya map tidak tumbuh
// tanpa batas pada daemon yang hidup lama.
func (l *Limiter) prune() {
	l.mu.Lock()
	defer l.mu.Unlock()
	sekarang := l.now()
	for k, h := range l.percobaan {
		if sekarang.Sub(h.pertama) >= l.jendela {
			delete(l.percobaan, k)
		}
	}
}
