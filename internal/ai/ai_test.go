package ai

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"github.com/razad/razad/internal/app"
	"github.com/razad/razad/internal/crypto"
	"github.com/razad/razad/internal/database"
	"github.com/razad/razad/internal/job"
)

type env struct {
	svc  *Service
	user string
	db   *sql.DB
}

func siapkan(t *testing.T) *env {
	t.Helper()
	t.Setenv("RAZAD_ALLOW_PRIVATE_EGRESS", "1")

	db, err := sql.Open("sqlite3", t.TempDir()+"/razad-ai.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, name, email, password_hash) VALUES ('u1','Satu','satu@example.com','x')`); err != nil {
		t.Fatal(err)
	}

	enc, err := crypto.New("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	appSvc := app.NewService(app.NewRepository(db), nil, enc, t.TempDir())
	jobSvc := job.NewService(job.NewRepository(db))

	return &env{
		svc:  NewService(NewRepository(db), enc, appSvc, jobSvc, nil),
		user: "u1",
		db:   db,
	}
}

func TestPresetLengkap(t *testing.T) {
	dilihat := map[string]bool{}
	for _, p := range Presets() {
		if p.ID == "" || p.Label == "" {
			t.Errorf("preset tanpa id/label: %#v", p)
		}
		if dilihat[p.ID] {
			t.Errorf("preset ganda: %s", p.ID)
		}
		dilihat[p.ID] = true
		if p.Kind != "openai" && p.Kind != "anthropic" {
			t.Errorf("%s: kind %q tidak dikenal", p.ID, p.Kind)
		}
		if p.BaseURL == "" && !p.Custom {
			t.Errorf("%s: base url kosong", p.ID)
		}
		if len(p.Models) == 0 && !p.Custom {
			t.Errorf("%s: tanpa model", p.ID)
		}
	}
	for _, wajib := range []string{"openai", "anthropic", "gemini", "deepseek", "openrouter", "groq", "mistral", "ollama"} {
		if !dilihat[wajib] {
			t.Errorf("preset populer %q hilang", wajib)
		}
	}
}

func TestSimpanValidasi(t *testing.T) {
	e := siapkan(t)

	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "openai", Enabled: boolPtr(true)}); err != ErrMissingKey {
		t.Errorf("tanpa kunci harus ErrMissingKey, dapat %v", err)
	}
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "tidak-ada"}); err != ErrUnknownProvider {
		t.Errorf("provider asing: %v", err)
	}
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "custom", APIKey: "k"}); err != ErrMissingBaseURL {
		t.Errorf("custom tanpa base url: %v", err)
	}
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "custom", BaseURL: "http://x/v1", APIKey: "k"}); err != ErrMissingModel {
		t.Errorf("custom tanpa model: %v", err)
	}

	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "openai", APIKey: "sk-uji", Enabled: boolPtr(true)}); err != nil {
		t.Fatalf("simpan: %v", err)
	}
	cfg, err := e.svc.Settings(e.user)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "openai" || cfg.Model != "gpt-4.1-mini" || !cfg.HasKey || !cfg.Enabled {
		t.Errorf("settings salah: %#v", cfg)
	}
	if cfg.BaseURL != "https://api.openai.com/v1" {
		t.Errorf("base url default tidak dipakai: %q", cfg.BaseURL)
	}

	// Kunci tersimpan terenkripsi, bukan teks biasa.
	row, _ := e.svc.repo.Get("org-" + e.user)
	if row.KeyEnc == "" || strings.Contains(row.KeyEnc, "sk-uji") {
		t.Errorf("kunci tidak terenkripsi: %q", row.KeyEnc)
	}
	plain, err := e.svc.enc.Decrypt(row.KeyEnc)
	if err != nil || string(plain) != "sk-uji" {
		t.Errorf("dekripsi salah: %q %v", plain, err)
	}

	// Ganti model tanpa mengirim ulang kunci tetap mempertahankan kunci.
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "openai", Model: "gpt-4.1", Enabled: boolPtr(true)}); err != nil {
		t.Fatalf("simpan model: %v", err)
	}
	cfg, _ = e.svc.Settings(e.user)
	if cfg.Model != "gpt-4.1" || !cfg.HasKey {
		t.Errorf("kunci hilang saat ganti model: %#v", cfg)
	}

	// Ollama tanpa kunci diperbolehkan.
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "ollama", Enabled: boolPtr(true)}); err != nil {
		t.Errorf("ollama tanpa kunci harus boleh: %v", err)
	}
}

// pura-puraProvider menjawab chat completions sesuai urutan yang diminta.
func puraPuraProvider(t *testing.T, balasan []string, periksa func(body []byte)) *httptest.Server {
	t.Helper()
	var urut int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if periksa != nil {
			periksa(raw)
		}
		if r.Header.Get("Authorization") == "" {
			t.Errorf("request tanpa Authorization")
		}
		w.Header().Set("Content-Type", "application/json")
		if urut >= len(balasan) {
			urut = len(balasan) - 1
		}
		io.WriteString(w, balasan[urut])
		urut++
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestChatMemanggilToolLaluMenjawab(t *testing.T) {
	var panggilan int
	srv := puraPuraProvider(t, []string{
		`{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"list_apps","arguments":"{}"}}]}}],"usage":{"total_tokens":12}}`,
		`{"choices":[{"message":{"content":"You have no apps yet."}}],"usage":{"total_tokens":20}}`,
	}, func(body []byte) {
		panggilan++
		if panggilan == 2 && !strings.Contains(string(body), `"role":"tool"`) {
			t.Errorf("putaran kedua harus membawa hasil tool: %s", body)
		}
	})

	e := siapkan(t)
	if err := e.svc.SaveSettings(e.user, SaveInput{
		Provider: "custom", BaseURL: srv.URL, Model: "uji", APIKey: "k", Enabled: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}

	hasil, err := e.svc.Chat(context.Background(), e.user, "Aplikasi apa yang saya punya?")
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if hasil.Reply != "You have no apps yet." {
		t.Errorf("jawaban salah: %q", hasil.Reply)
	}
	if len(hasil.Tools) != 1 || hasil.Tools[0].Name != "list_apps" || hasil.Tools[0].Error {
		t.Errorf("jejak tool salah: %#v", hasil.Tools)
	}
	if hasil.Usage != 32 {
		t.Errorf("usage harus dijumlahkan: %d", hasil.Usage)
	}
}

func TestChatMenolakToolTakDikenal(t *testing.T) {
	srv := puraPuraProvider(t, []string{
		`{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"drop_database","arguments":"{}"}}]}}]}`,
		`{"choices":[{"message":{"content":"That tool does not exist."}}]}`,
	}, nil)

	e := siapkan(t)
	_ = e.svc.SaveSettings(e.user, SaveInput{Provider: "custom", BaseURL: srv.URL, Model: "uji", APIKey: "k", Enabled: boolPtr(true)})

	hasil, err := e.svc.Chat(context.Background(), e.user, "hapus database")
	if err != nil {
		t.Fatal(err)
	}
	if len(hasil.Tools) != 1 || !hasil.Tools[0].Error {
		t.Errorf("tool asing harus ditandai error: %#v", hasil.Tools)
	}
}

func TestTestFor(t *testing.T) {
	srv := puraPuraProvider(t, []string{`{"choices":[{"message":{"content":"ok"}}]}`}, nil)
	e := siapkan(t)
	_ = e.svc.SaveSettings(e.user, SaveInput{Provider: "custom", BaseURL: srv.URL, Model: "uji", APIKey: "k", Enabled: boolPtr(true)})

	hasil, err := e.svc.TestFor(context.Background(), e.user)
	if err != nil {
		t.Fatal(err)
	}
	if hasil.Reply != "ok" {
		t.Errorf("jawaban tes: %q", hasil.Reply)
	}
}

func TestTanpaKonfigurasi(t *testing.T) {
	e := siapkan(t)
	if _, err := e.svc.Chat(context.Background(), e.user, "halo"); err != ErrNoSettings {
		t.Errorf("tanpa konfigurasi: %v", err)
	}
}

func boolPtr(b bool) *bool { return &b }

func TestEnabledTidakIkutMatiSaatFieldDihilangkan(t *testing.T) {
	e := siapkan(t)
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "openai", APIKey: "k", Enabled: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	// Ganti model tanpa mengirim enabled: flag harus tetap true.
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "openai", Model: "gpt-4.1"}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := e.svc.Settings(e.user)
	if !cfg.Enabled {
		t.Error("enabled ikut mati padahal field tidak dikirim")
	}
	if err := e.svc.SaveSettings(e.user, SaveInput{Provider: "openai", Enabled: boolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	cfg, _ = e.svc.Settings(e.user)
	if cfg.Enabled {
		t.Error("enabled=false harus disimpan")
	}
}

func TestFormatAnthropic(t *testing.T) {
	var putaran int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path salah: %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "kunci-ant" {
			t.Errorf("x-api-key tidak dikirim")
		}
		if r.Header.Get("anthropic-version") == "" {
			t.Errorf("anthropic-version tidak dikirim")
		}
		raw, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if putaran == 0 {
			putaran++
			if !strings.Contains(string(raw), `"tool_use"`) && !strings.Contains(string(raw), `"tools"`) {
				t.Errorf("request pertama harus membawa tools: %s", raw)
			}
			io.WriteString(w, `{"content":[{"type":"text","text":"Saya cek dulu."},{"type":"tool_use","id":"tu1","name":"list_apps","input":{}}],"usage":{"input_tokens":10,"output_tokens":5}}`)
			return
		}
		if !strings.Contains(string(raw), `"tool_result"`) {
			t.Errorf("request kedua harus membawa tool_result: %s", raw)
		}
		io.WriteString(w, `{"content":[{"type":"text","text":"Tidak ada aplikasi."}],"usage":{"input_tokens":12,"output_tokens":4}}`)
	}))
	defer srv.Close()

	e := siapkan(t)
	if err := e.svc.SaveSettings(e.user, SaveInput{
		Provider: "anthropic", BaseURL: srv.URL, Model: "claude-sonnet-4-5", APIKey: "kunci-ant", Enabled: boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}
	hasil, err := e.svc.Chat(context.Background(), e.user, "Ada aplikasi?")
	if err != nil {
		t.Fatalf("chat anthropic: %v", err)
	}
	if hasil.Reply != "Tidak ada aplikasi." {
		t.Errorf("jawaban: %q", hasil.Reply)
	}
	if len(hasil.Tools) != 1 || hasil.Tools[0].Name != "list_apps" {
		t.Errorf("tool tidak tereksekusi: %#v", hasil.Tools)
	}
	if hasil.Usage != 31 {
		t.Errorf("usage: %d", hasil.Usage)
	}
}
