package notification

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/razad/razad/internal/crypto"
)

// Service manages channels and delivers events to them.
type Service struct {
	repo   *Repository
	enc    *crypto.Encrypter
	client *http.Client
	now    func() time.Time
}

// NewService wires the notifier. A nil encrypter disables URL storage, which
// only happens in tests that do not create channels.
func NewService(repo *Repository, enc *crypto.Encrypter) *Service {
	return &Service{
		repo:   repo,
		enc:    enc,
		client: &http.Client{Timeout: 8 * time.Second},
		now:    time.Now,
	}
}

// List returns every channel with its URL reduced to a hint.
func (s *Service) List() ([]Channel, error) { return s.repo.List() }

// Create validates and stores a channel. The URL is encrypted at rest.
func (s *Service) Create(name, kind, rawURL string, events []string) (*Channel, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("notification: name must not be empty")
	}
	if kind != KindWebhook && kind != KindSlack && kind != KindDiscord {
		return nil, fmt.Errorf("notification: unknown kind %q", kind)
	}

	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("notification: url must be an absolute http(s) URL")
	}

	if len(events) == 0 {
		return nil, errors.New("notification: pick at least one event")
	}
	for _, e := range events {
		if !validEvent(e) {
			return nil, fmt.Errorf("notification: unknown event %q", e)
		}
	}

	terenkripsi, err := s.enc.Encrypt([]byte(u.String()))
	if err != nil {
		return nil, fmt.Errorf("notification: encrypt url: %w", err)
	}

	id, err := s.repo.Create(name, kind, terenkripsi, hintURL(u), strings.Join(events, ","), s.now())
	if err != nil {
		return nil, err
	}
	ch, _, err := s.repo.Find(id)
	return ch, err
}

// SetEnabled pauses or resumes a channel.
func (s *Service) SetEnabled(id string, enabled bool) error {
	return s.repo.SetEnabled(id, enabled)
}

// Delete removes a channel.
func (s *Service) Delete(id string) error { return s.repo.Delete(id) }

// Test sends a fixed payload to one channel so the operator can check it.
func (s *Service) Test(id string) error {
	ch, terenkripsi, err := s.repo.Find(id)
	if err != nil {
		return err
	}
	tujuan, err := s.enc.Decrypt(terenkripsi)
	if err != nil {
		return fmt.Errorf("notification: decrypt url: %w", err)
	}
	return s.kirim(*ch, string(tujuan), Payload{
		Event:   "test",
		Title:   "Razad test notification",
		Message: "Kalau kamu membaca ini, kanal notifikasi sudah tersambung.",
		At:      s.now().UTC(),
	})
}

// Notify sends an event to every enabled channel subscribed to it and returns
// the errors it hit. Delivery never blocks the caller's main work.
func (s *Service) Notify(p Payload) []string {
	channels, urls, err := s.repo.EnabledFor(p.Event)
	if err != nil {
		return []string{err.Error()}
	}

	var gagal []string
	for _, ch := range channels {
		terenkripsi := urls[ch.ID]
		tujuan, err := s.enc.Decrypt(terenkripsi)
		if err != nil {
			gagal = append(gagal, fmt.Sprintf("%s: decrypt url: %v", ch.Name, err))
			continue
		}
		if err := s.kirim(ch, string(tujuan), p); err != nil {
			gagal = append(gagal, fmt.Sprintf("%s: %v", ch.Name, err))
		}
	}
	return gagal
}

// NotifyJobFailed is the hook the scheduler calls when a run fails.
func (s *Service) NotifyJobFailed(nama, kind, pesan string) {
	s.Notify(Payload{
		Event:   EventJobFailed,
		Title:   fmt.Sprintf("Job gagal: %s", nama),
		Message: pesan,
		Job:     nama,
		JobKind: kind,
		Error:   pesan,
		At:      s.now().UTC(),
	})
}

// NotifyDeployFailed is the hook the app service calls when a deploy fails.
func (s *Service) NotifyDeployFailed(appName, appID, deploymentID, pesan string) {
	s.Notify(Payload{
		Event:   EventDeployFailed,
		Title:   fmt.Sprintf("Deploy gagal: %s", appName),
		Message: pesan,
		App:     appName,
		Deploy:  deploymentID,
		Error:   pesan,
		At:      s.now().UTC(),
	})
}

// NotifyDiskWarning reports a volume that crossed a threshold.
func (s *Service) NotifyDiskWarning(level string, persen, warnPersen, critPersen float64, sisa, total uint64) {
	status := "hampir penuh"
	if level == "crit" {
		status = "kritis"
	}
	s.Notify(Payload{
		Event: EventDiskWarning,
		Title: "Kapasitas disk " + status,
		Message: fmt.Sprintf(
			"Volume data terpakai %.1f%% (peringatan %.0f%%, kritis %.0f%%); sisa %s dari %s.",
			persen, warnPersen, critPersen, fmtBytes(sisa), fmtBytes(total),
		),
		At: s.now().UTC(),
	})
}

func fmtBytes(n uint64) string {
	const (
		kb = 1024
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (s *Service) kirim(ch Channel, tujuan string, p Payload) error {
	body, err := bangunBody(ch.Kind, p)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, tujuan, bytes.NewReader(body))
	if err != nil {
		// URL rusak tidak boleh tercetak utuh karena berisi rahasia.
		_ = s.repo.TouchDelivery(ch.ID, "invalid url", s.now())
		return errors.New("notification: invalid destination")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "razad-notifier/1.0")

	resp, err := s.client.Do(req)
	if err != nil {
		_ = s.repo.TouchDelivery(ch.ID, "network error", s.now())
		return fmt.Errorf("network error: %w", err)
	}
	defer resp.Body.Close()

	cuplikan, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = s.repo.TouchDelivery(ch.ID, fmt.Sprintf("%d", resp.StatusCode), s.now())
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(cuplikan)))
	}

	_ = s.repo.TouchDelivery(ch.ID, fmt.Sprintf("%d", resp.StatusCode), s.now())
	return nil
}

func bangunBody(kind string, p Payload) ([]byte, error) {
	switch kind {
	case KindSlack:
		return json.Marshal(map[string]string{"text": fmt.Sprintf("*%s*\n%s", p.Title, p.Message)})
	case KindDiscord:
		return json.Marshal(map[string]string{"content": fmt.Sprintf("**%s**\n%s", p.Title, p.Message)})
	default:
		return json.Marshal(p)
	}
}

func validEvent(e string) bool {
	for _, dikenal := range Events {
		if dikenal == e {
			return true
		}
	}
	return false
}

// hintURL keeps the destination recognisable without exposing the path, which
// usually carries the webhook token.
func hintURL(u *url.URL) string {
	hint := u.Scheme + "://" + u.Host
	if u.Path != "" && u.Path != "/" {
		hint += "/…"
	}
	return hint
}
