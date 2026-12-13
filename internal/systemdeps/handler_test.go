package systemdeps

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

func operatorRequest(method, path, body string, operator bool, remote string) *http.Request {
	r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	r.RemoteAddr = remote
	ctx := requestctx.WithUserID(r.Context(), "u1")
	ctx = context.WithValue(ctx, auth.ContextUserKey, &auth.UserInfo{ID: "u1", IsOperator: operator})
	return r.WithContext(ctx)
}

func TestInstallRejectsNonOperator(t *testing.T) {
	h := NewHandler(NewServiceWithRunner(&fakeRunner{}))
	rec := httptest.NewRecorder()
	h.Install(rec, operatorRequest(http.MethodPost, "/api/v1/system/dependencies/install", `{"profile_id":"php","password":"x"}`, false, "127.0.0.1:1"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestInstallRejectsPlainRemote(t *testing.T) {
	h := NewHandler(NewServiceWithRunner(&fakeRunner{}))
	rec := httptest.NewRecorder()
	h.Install(rec, operatorRequest(http.MethodPost, "/api/v1/system/dependencies/install", `{"profile_id":"php","password":"x"}`, true, "203.0.113.9:5555"))
	if rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte("tls_required")) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestInstallRejectsNewlinePassword(t *testing.T) {
	h := NewHandler(NewServiceWithRunner(&fakeRunner{}))
	rec := httptest.NewRecorder()
	h.Install(rec, operatorRequest(http.MethodPost, "/api/v1/system/dependencies/install", `{"profile_id":"php","password":"a\nb"}`, true, "127.0.0.1:1"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestInstallAcceptsTrustedNetwork(t *testing.T) {
	svc := NewServiceWithRunner(&fakeRunner{})
	svc.installed = func(Profile) bool { return false }
	h := NewHandler(svc)
	if err := h.SetTrustedNetworks([]string{"203.0.113.0/24"}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.Install(rec, operatorRequest(http.MethodPost, "/api/v1/system/dependencies/install", `{"profile_id":"php","password":"x"}`, true, "203.0.113.9:5555"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestInstallAcceptsLoopbackOperator(t *testing.T) {
	svc := NewServiceWithRunner(&fakeRunner{})
	svc.installed = func(Profile) bool { return false }
	h := NewHandler(svc)
	rec := httptest.NewRecorder()
	h.Install(rec, operatorRequest(http.MethodPost, "/api/v1/system/dependencies/install", `{"profile_id":"php","password":"x"}`, true, "127.0.0.1:4444"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"x"`)) {
		t.Fatal("response echoed the password")
	}
}
