package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/razad/razad/internal/auth"
	"github.com/razad/razad/internal/requestctx"
)

func TestHandlerRender(t *testing.T) {
	h := NewHandler(NewService(t.TempDir()), nil)
	body, _ := json.Marshal(map[string]any{
		"name":          "app-one",
		"domain":        "app.example.com",
		"upstream_host": "127.0.0.1",
		"upstream_port": 8080,
		"tls":           false,
		"body_limit_mb": 20,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/proxy/render", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "user-1"))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), "org-1"))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), "org-1"))
	rr := httptest.NewRecorder()

	h.Render(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "proxy_pass http://127.0.0.1:8080;") {
		t.Fatalf("response missing config: %s", rr.Body.String())
	}
}

func TestHandlerApplyAndRollback(t *testing.T) {
	base := t.TempDir()
	h := NewHandler(NewService(base), nil)
	binding := map[string]any{
		"name":          "app-one",
		"domain":        "app.example.com",
		"upstream_host": "127.0.0.1",
		"upstream_port": 8080,
	}

	applyBody, _ := json.Marshal(binding)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/proxy/apply", bytes.NewReader(applyBody))
	req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "user-1"))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), "org-1"))
	req = req.WithContext(requestctx.WithOrgID(req.Context(), "org-1"))
	rr := httptest.NewRecorder()
	h.Apply(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("apply failed: %d %s", rr.Code, rr.Body.String())
	}
	for _, p := range []string{"sites-available/org-1--app-one.conf", "sites-enabled/org-1--app-one.conf", "backups/org-1--app-one.conf.bak"} {
		if _, err := os.Stat(filepath.Join(base, p)); err != nil {
			t.Fatalf("expected file %s: %v", p, err)
		}
	}

	// Simulate drift and rollback.
	enabled := filepath.Join(base, "sites-enabled", "org-1--app-one.conf")
	if err := os.WriteFile(enabled, []byte("changed"), 0o644); err != nil {
		t.Fatalf("write drift failed: %v", err)
	}
	rbReq := httptest.NewRequest(http.MethodPost, "/api/v1/proxy/rollback", bytes.NewReader(applyBody))
	rbReq = rbReq.WithContext(context.WithValue(rbReq.Context(), auth.ContextUserIDKey, "user-1"))
	rbReq = rbReq.WithContext(requestctx.WithOrgID(rbReq.Context(), "org-1"))
	rr = httptest.NewRecorder()
	h.Rollback(rr, rbReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("rollback failed: %d %s", rr.Code, rr.Body.String())
	}
	data, err := os.ReadFile(enabled)
	if err != nil {
		t.Fatalf("read enabled failed: %v", err)
	}
	if !strings.Contains(string(data), "server_name app.example.com;") {
		t.Fatalf("rollback did not restore config: %s", string(data))
	}
}

type fakeProxyDomains struct{ port int }

func (f fakeProxyDomains) DomainInOrg(string, string) (bool, error)     { return true, nil }
func (f fakeProxyDomains) DomainVerified(string, string) (bool, error) { return true, nil }
func (f fakeProxyDomains) PortInOrg(_ string, port int) (bool, error)  { return port == f.port, nil }

func TestApplyRejectsUnallocatedAndNonLoopbackUpstream(t *testing.T) {
	h := NewHandler(NewService(t.TempDir()), nil)
	h.SetDomainLookup(fakeProxyDomains{port: 3003})
	cases := []struct {
		name string
		host string
		port int
		code int
	}{
		{"unallocated port", "127.0.0.1", 4000, http.StatusForbidden},
		{"metadata host", "169.254.169.254", 3003, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{
				"name": "app-one", "domain": "app.example.com",
				"upstream_host": tc.host, "upstream_port": tc.port,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/proxy/apply", bytes.NewReader(body))
			req = req.WithContext(context.WithValue(req.Context(), auth.ContextUserIDKey, "user-1"))
			req = req.WithContext(requestctx.WithOrgID(req.Context(), "org-1"))
			rr := httptest.NewRecorder()
			h.Apply(rr, req)
			if rr.Code != tc.code {
				t.Fatalf("status=%d want %d body=%s", rr.Code, tc.code, rr.Body.String())
			}
		})
	}
}
