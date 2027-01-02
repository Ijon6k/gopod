package notifications

import "time"

const (
	EventDeploySucceeded  = "deploy.succeeded"
	EventDeployFailed     = "deploy.failed"
	EventBackupSucceeded  = "backup.succeeded"
	EventBackupFailed     = "backup.failed"
	EventContainerAlert   = "container.alert"
	EventServiceLifecycle = "service.lifecycle"
	EventDomainChanged    = "domain.changed"
	EventSecurityAlert    = "security.alert"
	EventUptimeDown       = "uptime.down"
	EventUptimeRecovered  = "uptime.recovered"
)

// ChannelConfig stores provider-specific credentials serialized and encrypted
// at rest via pkg/crypto.
type ChannelConfig struct {
	WebhookURL    string `json:"webhookUrl,omitempty"`
	SigningSecret string `json:"signingSecret,omitempty"`
	BotToken      string `json:"botToken,omitempty"`
	ChatID        string `json:"chatId,omitempty"`
	SMTPHost      string `json:"smtpHost,omitempty"`
	SMTPPort      int    `json:"smtpPort,omitempty"`
	SMTPUser      string `json:"smtpUser,omitempty"`
	SMTPPass      string `json:"smtpPass,omitempty"`
	SMTPFrom      string `json:"smtpFrom,omitempty"`
	SMTPTo        string `json:"smtpTo,omitempty"`
	SMTPTLS       string `json:"smtpTls,omitempty"`
}

// Channel represents a sanitized notification destination exposed over HTTP.
type Channel struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Provider         string     `json:"provider"` // "discord" | "telegram" | "smtp" | "webhook"
	Events           []string   `json:"events"`
	ProjectID        string     `json:"projectId,omitempty"`
	ServiceID        string     `json:"serviceId,omitempty"`
	Enabled          bool       `json:"enabled"`
	WebhookHint      string     `json:"webhookHint,omitempty"`
	HasSigningSecret bool       `json:"hasSigningSecret,omitempty"`
	ChatID           string     `json:"chatId,omitempty"`
	SMTPHost         string     `json:"smtpHost,omitempty"`
	SMTPPort         int        `json:"smtpPort,omitempty"`
	SMTPUser         string     `json:"smtpUser,omitempty"`
	SMTPFrom         string     `json:"smtpFrom,omitempty"`
	SMTPTo           string     `json:"smtpTo,omitempty"`
	SMTPTLS          string     `json:"smtpTls,omitempty"`
	HasSecret        bool       `json:"hasSecret"`
	LastError        string     `json:"lastError,omitempty"`
	LastSentAt       *time.Time `json:"lastSentAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
}

// UpsertChannelRequest creates or updates a notification channel.
type UpsertChannelRequest struct {
	Name          string   `json:"name"`
	Provider      string   `json:"provider"`
	WebhookURL    string   `json:"webhookUrl"`
	SigningSecret string   `json:"signingSecret"`
	BotToken      string   `json:"botToken"`
	ChatID        string   `json:"chatId"`
	SMTPHost      string   `json:"smtpHost"`
	SMTPPort      int      `json:"smtpPort"`
	SMTPUser      string   `json:"smtpUser"`
	SMTPPass      string   `json:"smtpPass"`
	SMTPFrom      string   `json:"smtpFrom"`
	SMTPTo        string   `json:"smtpTo"`
	SMTPTLS       string   `json:"smtpTls"`
	Events        []string `json:"events"`
	ProjectID     *string  `json:"projectId"`
	ServiceID     *string  `json:"serviceId"`
	Enabled       *bool    `json:"enabled"`
}
