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
)

// ChannelConfig stores provider-specific credentials serialized and encrypted
// at rest via pkg/crypto.
type ChannelConfig struct {
	WebhookURL string `json:"webhookUrl,omitempty"`
	BotToken   string `json:"botToken,omitempty"`
	ChatID     string `json:"chatId,omitempty"`
}

// Channel represents a sanitized notification destination exposed over HTTP.
type Channel struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Provider    string     `json:"provider"` // "discord" | "telegram"
	Events      []string   `json:"events"`
	ProjectID   string     `json:"projectId,omitempty"`
	ServiceID   string     `json:"serviceId,omitempty"`
	Enabled     bool       `json:"enabled"`
	WebhookHint string     `json:"webhookHint,omitempty"`
	ChatID      string     `json:"chatId,omitempty"`
	HasSecret   bool       `json:"hasSecret"`
	LastError   string     `json:"lastError,omitempty"`
	LastSentAt  *time.Time `json:"lastSentAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// UpsertChannelRequest creates or updates a notification channel.
type UpsertChannelRequest struct {
	Name       string   `json:"name"`
	Provider   string   `json:"provider"`
	WebhookURL string   `json:"webhookUrl"`
	BotToken   string   `json:"botToken"`
	ChatID     string   `json:"chatId"`
	Events     []string `json:"events"`
	ProjectID  *string  `json:"projectId"`
	ServiceID  *string  `json:"serviceId"`
	Enabled    *bool    `json:"enabled"`
}
