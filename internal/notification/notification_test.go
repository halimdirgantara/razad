package notification

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/razad/razad/internal/crypto"
	"github.com/razad/razad/internal/database"

	_ "github.com/mattn/go-sqlite3"
)

func siapkan(t *testing.T) (*Service, *Repository) {
	t.Setenv("RAZAD_ALLOW_PRIVATE_EGRESS", "1")
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "razad.db"))
	if err != nil {
		t.Fatalf("buka db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatalf("migrasi: %v", err)
	}
	enc, err := crypto.New("kunci-uji-notifikasi")
	if err != nil {
		t.Fatalf("kunci: %v", err)
	}
	repo := NewRepository(db)
	return NewService(repo, enc), repo
}

func TestTelegramDelivery(t *testing.T) {
	svc, _ := siapkan(t)
	type pesan struct {
		ChatID string `json:"chat_id"`
		Text   string `json:"text"`
	}
	masuk := make(chan pesan, 1)
	var jalur string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jalur = r.URL.Path
		var p pesan
		_ = json.NewDecoder(r.Body).Decode(&p)
		masuk <- p
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	svc.telegramBase = srv.URL

	token := "123456:abcdefghijklmnopqrstuvwxyz"
	ch, err := svc.CreateTelegram("Ops Telegram", token, "-1001234567890", []string{EventDeployFailed})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if ch.Kind != KindTelegram || ch.Hint != "telegram: -1001234567890" {
		t.Fatalf("channel: %+v", ch)
	}
	if gagal := svc.Notify(Payload{Event: EventDeployFailed, Title: "Deploy gagal: web", Message: "build error"}); len(gagal) != 0 {
		t.Fatalf("notify: %v", gagal)
	}
	p := <-masuk
	if p.ChatID != "-1001234567890" || p.Text != "Deploy gagal: web\n\nbuild error" {
		t.Fatalf("payload: %+v", p)
	}
	if jalur != "/bot"+token+"/sendMessage" {
		t.Fatalf("path: %s", jalur)
	}
}

func TestTelegramValidation(t *testing.T) {
	svc, _ := siapkan(t)
	for _, k := range []struct {
		name, token, chat string
	}{
		{"", "123456:abcdefghijklmnopqrstuvwxyz", "123"},
		{"Ops", "bukan-token", "123"},
		{"Ops", "123456:abcdefghijklmnopqrstuvwxyz", "chat salah"},
	} {
		if _, err := svc.CreateTelegram(k.name, k.token, k.chat, []string{EventJobFailed}); err == nil {
			t.Errorf("mau error untuk %+v", k)
		}
	}
}

func TestCreateValidasi(t *testing.T) {
	svc, _ := siapkan(t)
	kasus := []struct {
		nama   string
		kind   string
		url    string
		events []string
	}{
		{"", KindWebhook, "https://contoh.test/hook", []string{EventJobFailed}},
		{"Kanal", KindWebhook, "ftp://contoh.test/hook", []string{EventJobFailed}},
		{"Kanal", KindWebhook, "contoh.test/hook", []string{EventJobFailed}},
		{"Kanal", "email", "https://contoh.test/hook", []string{EventJobFailed}},
		{"Kanal", KindWebhook, "https://contoh.test/hook", nil},
		{"Kanal", KindWebhook, "https://contoh.test/hook", []string{"aneh"}},
	}
	for i, k := range kasus {
		if _, err := svc.Create(k.nama, k.kind, k.url, k.events); err == nil {
			t.Errorf("kasus %d: mau error", i)
		}
	}
}

func TestURLDisamarkan(t *testing.T) {
	svc, repo := siapkan(t)
	ch, err := svc.Create("Discord", KindDiscord, "https://discord.com/api/webhooks/123/rahasia", []string{EventJobFailed})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if ch.Hint != "https://discord.com/…" {
		t.Errorf("hint: %q", ch.Hint)
	}

	daftar, err := svc.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(daftar) != 1 {
		t.Fatalf("jumlah: %d", len(daftar))
	}
	raw, _ := json.Marshal(daftar[0])
	if string(raw) == "" || json.Valid(raw) == false {
		t.Fatal("json tidak valid")
	}
	if contains(string(raw), "rahasia") {
		t.Errorf("URL asli bocor di JSON: %s", raw)
	}

	_, terenkripsi, err := repo.Find(ch.ID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if contains(terenkripsi, "rahasia") {
		t.Error("URL tersimpan tanpa enkripsi")
	}
}

func TestNotifyMengirimPayload(t *testing.T) {
	svc, repo := siapkan(t)

	type terima struct {
		Event   string `json:"event"`
		Title   string `json:"title"`
		Message string `json:"message"`
		Job     string `json:"job"`
	}
	masuk := make(chan terima, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p terima
		_ = json.NewDecoder(r.Body).Decode(&p)
		masuk <- p
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ch, err := svc.Create("Ops", KindWebhook, srv.URL+"/hook", []string{EventJobFailed})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if gagal := svc.Notify(Payload{
		Event: EventJobFailed, Title: "Job gagal: Backup", Message: "disk penuh", Job: "Backup",
	}); len(gagal) != 0 {
		t.Fatalf("pengiriman gagal: %v", gagal)
	}

	p := <-masuk
	if p.Event != EventJobFailed || p.Job != "Backup" || p.Message != "disk penuh" {
		t.Errorf("payload: %+v", p)
	}

	ditemukan, _, err := repo.Find(ch.ID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if ditemukan.LastStatus != "200" {
		t.Errorf("status terakhir: %q", ditemukan.LastStatus)
	}
}

func TestNotifyMenghormatiKanal(t *testing.T) {
	svc, _ := siapkan(t)

	var dipanggil int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dipanggil++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	aktif, err := svc.Create("Aktif", KindWebhook, srv.URL+"/a", []string{EventJobFailed})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetEnabled(aktif.ID, false); err != nil {
		t.Fatal(err)
	}

	svc.Notify(Payload{Event: EventJobFailed, Title: "x"})
	if dipanggil != 0 {
		t.Errorf("kanal nonaktif tetap dipanggil: %d", dipanggil)
	}

	svc.Notify(Payload{Event: "event_lain", Title: "x"})
	if dipanggil != 0 {
		t.Errorf("event lain tetap dikirim: %d", dipanggil)
	}
}

func TestKirimGagalMencatatStatus(t *testing.T) {
	svc, repo := siapkan(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rusak", http.StatusInternalServerError)
	}))
	defer srv.Close()

	ch, err := svc.Create("Rusak", KindWebhook, srv.URL+"/hook", []string{EventJobFailed})
	if err != nil {
		t.Fatal(err)
	}

	gagal := svc.Notify(Payload{Event: EventJobFailed, Title: "x", Message: "y"})
	if len(gagal) != 1 {
		t.Fatalf("mau satu kegagalan, dapat %v", gagal)
	}

	ditemukan, _, err := repo.Find(ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ditemukan.LastStatus != "500" {
		t.Errorf("status terakhir: %q", ditemukan.LastStatus)
	}
}

func TestTestMengirimPayloadTest(t *testing.T) {
	svc, _ := siapkan(t)
	// Kanal Slack menerima {"text": ...}, bukan struct Payload.
	masuk := make(chan map[string]string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]string
		_ = json.NewDecoder(r.Body).Decode(&p)
		masuk <- p
	}))
	defer srv.Close()

	ch, err := svc.Create("Slack", KindSlack, srv.URL+"/hook", []string{EventJobFailed})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Test(ch.ID); err != nil {
		t.Fatalf("test: %v", err)
	}
	p := <-masuk
	if !contains(p["text"], "test notification") {
		t.Errorf("payload test: %+v", p)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
