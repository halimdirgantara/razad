package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/razad/razad/internal/auth"
)

func TestHandlerRequiresOperator(t *testing.T) {
	h := &Handler{Version: "v1.0.0", Checker: NewChecker("")}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/update", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u-1"}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("member must be refused, got %d", rr.Code)
	}
}

func TestHandlerRefusesDevBuildUpdate(t *testing.T) {
	h := &Handler{Version: "dev", Checker: NewChecker(""), RunUpdate: func(context.Context) error { return nil }}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/update", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u-1", IsOperator: true}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("dev build must not self-update, got %d", rr.Code)
	}
}

func TestApplyStartsRunnerWhenNewer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v1.1.0","html_url":"https://example.test"}`))
	}))
	defer srv.Close()
	called := make(chan struct{}, 1)
	h := &Handler{
		Version:       "v1.0.0",
		Checker:       NewChecker(""),
		InstalledPath: "",
		RunUpdate:     func(context.Context) error { called <- struct{}{}; return nil },
	}
	h.Checker.APIBase = srv.URL
	h.InstalledPath = executableForTest(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/update", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u-1", IsOperator: true}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d: %s", rr.Code, rr.Body.String())
	}
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("RunUpdate was not invoked")
	}
}

func executableForTest(t *testing.T) string {
	t.Helper()
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Skip("no /proc/self/exe")
	}
	return exe
}
