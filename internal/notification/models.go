package notification

import "time"

// Channel kinds decide the payload shape.
const (
	KindWebhook  = "webhook"
	KindSlack    = "slack"
	KindDiscord  = "discord"
	KindTelegram = "telegram"
)

// Event names a channel can subscribe to.
const (
	EventJobFailed    = "job_failed"
	EventDeployFailed = "deploy_failed"
	EventDiskWarning  = "disk_warning"
)

// Events lists the events the daemon can emit today.
var Events = []string{EventJobFailed, EventDeployFailed, EventDiskWarning}

// Channel is one outbound webhook. URL is never serialised; only Hint is.
type Channel struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Hint       string     `json:"url_hint"`
	Events     []string   `json:"events"`
	Enabled    bool       `json:"enabled"`
	LastStatus string     `json:"last_status,omitempty"`
	LastSentAt *time.Time `json:"last_sent_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Payload is what actually leaves the daemon.
type Payload struct {
	Event   string    `json:"event"`
	Title   string    `json:"title"`
	Message string    `json:"message"`
	Job     string    `json:"job,omitempty"`
	JobKind string    `json:"job_kind,omitempty"`
	App     string    `json:"app,omitempty"`
	Deploy  string    `json:"deployment_id,omitempty"`
	Error   string    `json:"error,omitempty"`
	At      time.Time `json:"at"`
}
