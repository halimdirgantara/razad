package appcenter

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeInstaller struct {
	out  string
	err  error
	seen string
}

func (f *fakeInstaller) InstallPackage(ctx context.Context, id string) (string, error) {
	f.seen = id
	return f.out, f.err
}

func TestStartRejectsUnknownPackage(t *testing.T) {
	svc := NewService(&fakeInstaller{})
	if _, err := svc.Start(context.Background(), "u1", "nope"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("err = %v", err)
	}
}

func TestStartRunsInstallerAndRecordsStatus(t *testing.T) {
	f := &fakeInstaller{out: "install output"}
	svc := NewService(f)
	st, err := svc.Start(context.Background(), "u1", "jq")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Running || st.PackageID != "jq" {
		t.Fatalf("status = %+v", st)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := svc.Status(); !got.Running {
			if got.State != "done" || got.Output != "install output" {
				t.Fatalf("status = %+v", got)
			}
			if f.seen != "jq" {
				t.Fatalf("installer saw %q", f.seen)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("install did not finish")
}
