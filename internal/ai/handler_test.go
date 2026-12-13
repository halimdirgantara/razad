package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/razad/razad/internal/requestctx"
)

func mintaAI(method, path, body string, userID string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	return r.WithContext(requestctx.WithUserID(context.Background(), userID))
}

func TestHandlerSimpanDanChat(t *testing.T) {
	t.Setenv("RAZAD_ALLOW_PRIVATE_EGRESS", "1")
	srv := puraPuraProvider(t, []string{
		`{"choices":[{"message":{"content":"Kamu punya 0 aplikasi."}}]}`,
	}, nil)
	e := siapkan(t)
	h := NewHandler(e.svc)
	h.SetOrgAdminCheck(func(orgID, userID string) (bool, error) { return true, nil })

	rec := httptest.NewRecorder()
	h.Settings(rec, mintaAI(http.MethodGet, "/api/v1/ai/settings", "", e.user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("awal harus configured false: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.Settings(rec, mintaAI(http.MethodPut, "/api/v1/ai/settings", `{"provider":"openai","enabled":true}`, e.user))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("tanpa kunci harus 400, dapat %d: %s", rec.Code, rec.Body.String())
	}

	body := `{"provider":"custom","base_url":"` + srv.URL + `","model":"uji","api_key":"sk-rahasia","enabled":true}`
	rec = httptest.NewRecorder()
	h.Settings(rec, mintaAI(http.MethodPut, "/api/v1/ai/settings", body, e.user))
	if rec.Code != http.StatusOK {
		t.Fatalf("simpan: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "sk-rahasia") {
		t.Error("API tidak boleh mengembalikan kunci")
	}
	var simpan struct {
		Configured bool      `json:"configured"`
		Settings   *Settings `json:"settings"`
	}
	json.Unmarshal(rec.Body.Bytes(), &simpan)
	if !simpan.Configured || !simpan.Settings.HasKey {
		t.Errorf("hasil simpan salah: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.Chat(rec, mintaAI(http.MethodPost, "/api/v1/ai/chat", `{"message":"berapa aplikasi saya?"}`, e.user))
	if rec.Code != http.StatusOK {
		t.Fatalf("chat: %d %s", rec.Code, rec.Body.String())
	}
	var chat ChatResult
	json.Unmarshal(rec.Body.Bytes(), &chat)
	if chat.Reply != "Kamu punya 0 aplikasi." {
		t.Errorf("jawaban: %q", chat.Reply)
	}

	rec = httptest.NewRecorder()
	h.Settings(rec, mintaAI(http.MethodDelete, "/api/v1/ai/settings", "", e.user))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("hapus: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.Chat(rec, mintaAI(http.MethodPost, "/api/v1/ai/chat", `{"message":"halo"}`, e.user))
	if rec.Code != http.StatusPreconditionFailed {
		t.Errorf("tanpa konfigurasi harus 412, dapat %d", rec.Code)
	}
}

func TestHandlerTanpaSesi(t *testing.T) {
	e := siapkan(t)
	h := NewHandler(e.svc)
	h.SetOrgAdminCheck(func(orgID, userID string) (bool, error) { return true, nil })
	rec := httptest.NewRecorder()
	h.Chat(rec, mintaAI(http.MethodPost, "/api/v1/ai/chat", `{"message":"halo"}`, ""))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("tanpa sesi harus 401, dapat %d", rec.Code)
	}
}

func TestSettingsWritesRequireAdmin(t *testing.T) {
	e := siapkan(t)
	h := NewHandler(e.svc)
	h.SetOrgAdminCheck(func(orgID, userID string) (bool, error) { return false, nil })

	rec := httptest.NewRecorder()
	h.Settings(rec, mintaAI(http.MethodPut, "/api/v1/ai/settings", `{"provider":"openai"}`, e.user))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "admin_required") {
		t.Fatalf("member PUT: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.Settings(rec, mintaAI(http.MethodDelete, "/api/v1/ai/settings", "", e.user))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("member DELETE: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.Settings(rec, mintaAI(http.MethodGet, "/api/v1/ai/settings", "", e.user))
	if rec.Code != http.StatusOK {
		t.Fatalf("member GET should stay readable: %d", rec.Code)
	}
}
