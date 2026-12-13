package systemdeps

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeRunner struct {
	mu      sync.Mutex
	calls   [][]string
	release chan struct{}
}

func (f *fakeRunner) Run(_ context.Context, password []byte, argv []string) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, argv)
	f.mu.Unlock()
	if f.release != nil {
		<-f.release
	}
	if len(password) == 0 {
		return "", ErrNoPassword
	}
	return "ok\n", nil
}

func waitState(t *testing.T, s *Service, want string) Status {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st := s.Status()
		if !st.Running && st.State == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("state never became %q: %+v", want, s.Status())
	return Status{}
}

func TestInstallSuccessZeroesPassword(t *testing.T) {
	r := &fakeRunner{}
	s := NewServiceWithRunner(r)
	s.installed = func(Profile) bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.calls) > 0 }
	password := []byte("rahasia")
	if err := s.Start(context.Background(), "u1", "php80", password); err != nil {
		t.Fatal(err)
	}
	st := waitState(t, s, "success")
	if st.ProfileID != "php80" || !strings.Contains(st.Log, "apt-get") {
		t.Fatalf("status: %+v", st)
	}
	if string(password) != strings.Repeat("\x00", len(password)) {
		t.Fatalf("password not zeroed: %q", password)
	}
	if len(r.calls) != len(Catalog[1].Steps) {
		t.Fatalf("calls: %d", len(r.calls))
	}
}

func TestStartValidation(t *testing.T) {
	s := NewServiceWithRunner(&fakeRunner{})
	s.installed = func(Profile) bool { return false }
	if err := s.Start(context.Background(), "u1", "php80", nil); err != ErrNoPassword {
		t.Fatalf("no password: %v", err)
	}
	if err := s.Start(context.Background(), "u1", "rm-rf", []byte("x")); err != ErrUnknownProfile {
		t.Fatalf("unknown profile: %v", err)
	}
	s.installed = func(Profile) bool { return true }
	if err := s.Start(context.Background(), "u1", "php80", []byte("x")); err != ErrInstalled {
		t.Fatalf("installed: %v", err)
	}
}

func TestOnlyOneInstallAtATime(t *testing.T) {
	r := &fakeRunner{release: make(chan struct{})}
	s := NewServiceWithRunner(r)
	s.installed = func(Profile) bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.calls) > 0 }
	if err := s.Start(context.Background(), "u1", "php80", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background(), "u1", "nodejs", []byte("x")); err != ErrBusy {
		t.Fatalf("second start: %v", err)
	}
	close(r.release)
	waitState(t, s, "success")
}

func TestStatusHasNoPassword(t *testing.T) {
	r := &fakeRunner{}
	s := NewServiceWithRunner(r)
	s.installed = func(Profile) bool { return false }
	secret := "SuperSecretRootPassword"
	if err := s.Start(context.Background(), "u1", "php", []byte(secret)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var st Status
	for time.Now().Before(deadline) {
		st = s.Status()
		if !st.Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(st.Log, secret) || strings.Contains(st.Error, secret) {
		t.Fatal("password leaked into status")
	}
}
