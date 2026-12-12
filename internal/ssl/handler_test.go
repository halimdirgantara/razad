package ssl

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

func TestHandlerIssue(t *testing.T) {
	svc := NewService(t.TempDir())
	svc.SetRepository(NewRepository(setupSSLDB(t)))
	svc.SetIssuer(&fakeIssuer{
		issueResult: &Certificate{
			Issuer:    "letsencrypt",
			Status:    "issued",
			ExpiresAt: timePtr(time.Now().Add(90 * 24 * time.Hour)),
		},
	})
	h := NewHandler(svc)

	body, _ := json.Marshal(map[string]any{
		"domain":  "app.example.com",
		"email":   "ops@example.com",
		"webroot": "/var/www/html",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ssl/issue", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "user-1"))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), "org-ssl-1"))
	rr := httptest.NewRecorder()

	h.Issue(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("unexpected status: %d body=%s", rr.Code, rr.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp["common_name"] != "app.example.com" {
		t.Errorf("response missing common_name: %s", rr.Body.String())
	}
}

func TestHandlerRenew(t *testing.T) {
	svc := NewService(t.TempDir())
	repo := NewRepository(setupSSLDB(t))
	svc.SetRepository(repo)
	issuer := &fakeIssuer{
		issueResult: &Certificate{
			Issuer:    "letsencrypt",
			Status:    "issued",
			ExpiresAt: timePtr(time.Now().Add(90 * 24 * time.Hour)),
		},
		renewResult: &Certificate{
			Issuer:    "letsencrypt",
			Status:    "renewed",
			ExpiresAt: timePtr(time.Now().Add(90 * 24 * time.Hour)),
		},
	}
	svc.SetIssuer(issuer)
	h := NewHandler(svc)

	// Seed an existing certificate so the renew path can find it.
	issueBody, _ := json.Marshal(map[string]any{
		"domain":  "app.example.com",
		"email":   "ops@example.com",
		"webroot": "/var/www/html",
	})
	issueReq := httptest.NewRequest(http.MethodPost, "/api/v1/ssl/issue", bytes.NewReader(issueBody))
	issueReq = issueReq.WithContext(context.WithValue(issueReq.Context(), auth.ContextUserIDKey, "user-1"))
	issueReq = issueReq.WithContext(requestctx.WithOrgID(issueReq.Context(), "org-ssl-1"))
	issueRR := httptest.NewRecorder()
	h.Issue(issueRR, issueReq)
	if issueRR.Code != http.StatusCreated {
		t.Fatalf("seed issue failed: %d %s", issueRR.Code, issueRR.Body.String())
	}

	body, _ := json.Marshal(map[string]any{"domain": "app.example.com"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ssl/renew", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "user-1"))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), "org-ssl-1"))
	rr := httptest.NewRecorder()

	h.Renew(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "app.example.com") {
		t.Errorf("response missing domain: %s", rr.Body.String())
	}
}
