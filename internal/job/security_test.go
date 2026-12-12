package job

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/razad/razad/internal/auth"
)

func TestJobRoutesRefuseNonOperators(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/jobs", nil)
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u-1"}))
	rr := httptest.NewRecorder()
	h.List(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("member must be refused, got %d", rr.Code)
	}
}
