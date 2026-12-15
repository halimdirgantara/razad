package appcenter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/razad/razad/internal/auth"
)

func TestInstallRequiresOperator(t *testing.T) {
	h := NewHandler(NewService(&fakeInstaller{}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/appcenter/install", strings.NewReader(`{"id":"jq"}`))
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u1", IsOperator: false}))
	rec := httptest.NewRecorder()
	h.Install(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}
