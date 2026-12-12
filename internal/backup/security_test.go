package backup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/razad/razad/internal/auth"
)

func TestBackupRoutesRefuseNonOperators(t *testing.T) {
	h := NewHandler(nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/backups", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u-1"}))
	rr := httptest.NewRecorder()

	h.List(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("member must be refused, got %d", rr.Code)
	}
}

func TestBackupRoutesRefuseAnonymous(t *testing.T) {
	h := NewHandler(nil)
	rr := httptest.NewRecorder()
	h.List(rr, httptest.NewRequest(http.MethodGet, "/api/v1/backups", nil))
	if rr.Code != http.StatusForbidden {
		t.Fatalf("anonymous must be refused, got %d", rr.Code)
	}
}
