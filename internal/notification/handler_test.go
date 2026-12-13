package notification

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/razad/razad/internal/auth"
)

func notificationRequest(method, path string, operator bool) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	return r.WithContext(context.WithValue(r.Context(), auth.ContextUserKey, &auth.UserInfo{ID: "u1", IsOperator: operator}))
}

func TestNotificationRoutesRequireOperator(t *testing.T) {
	svc, _ := siapkan(t)
	h := NewHandler(svc)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/notifications"},
		{http.MethodPost, "/api/v1/notifications"},
		{http.MethodDelete, "/api/v1/notifications/x"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := notificationRequest(c.method, c.path, false)
		switch c.path {
		case "/api/v1/notifications":
			if c.method == http.MethodGet {
				h.List(rec, req)
			} else {
				h.Create(rec, req)
			}
		default:
			h.Item(rec, req)
		}
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as member = %d, want 403", c.method, c.path, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	h.List(rec, notificationRequest(http.MethodGet, "/api/v1/notifications", true))
	if rec.Code != http.StatusOK {
		t.Errorf("operator list = %d %s", rec.Code, rec.Body.String())
	}
}
