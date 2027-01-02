package dns

import (
	"context"
	"strings"
	"time"
)

// ProviderType identifies a supported DNS provider adapter.
type ProviderType string

const (
	ProviderCloudflare   ProviderType = "cloudflare"
	ProviderHetzner      ProviderType = "hetzner"
	ProviderDigitalOcean ProviderType = "digitalocean"
	ProviderPorkbun      ProviderType = "porkbun"
	ProviderRoute53      ProviderType = "route53"
	ProviderWebhook      ProviderType = "webhook"
)

// ValidProviderType reports whether t is a supported DNS provider identifier.
func ValidProviderType(t string) bool {
	switch ProviderType(strings.ToLower(strings.TrimSpace(t))) {
	case ProviderCloudflare, ProviderHetzner, ProviderDigitalOcean, ProviderPorkbun, ProviderRoute53, ProviderWebhook:
		return true
	default:
		return false
	}
}

// DNSProvider stores encrypted credentials and non-secret configuration for a DNS provider.
type DNSProvider struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	ProviderType   string            `json:"providerType"`
	Credentials    map[string]string `json:"-"`
	Config         map[string]string `json:"config,omitempty"`
	HasCredentials bool              `json:"hasCredentials"`
	CreatedAt      time.Time         `json:"createdAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
}

// ProviderSummary exposes only non-sensitive metadata for domain selectors.
type ProviderSummary struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ProviderType string `json:"providerType"`
}

// Zone represents a DNS zone managed by a provider.
type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Record represents a DNS resource record managed by GoPod.
type Record struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"` // "A", "AAAA", "CNAME"
	Name    string `json:"name"` // FQDN
	Content string `json:"content"`
	TTL     int    `json:"ttl,omitempty"`
	Proxied bool   `json:"proxied,omitempty"`
}

// Adapter defines the vendor-agnostic DNS provider contract.
type Adapter interface {
	Validate(ctx context.Context) error
	ListZones(ctx context.Context) ([]Zone, error)
	UpsertRecord(ctx context.Context, zone Zone, rec Record) (string, error)
	DeleteRecord(ctx context.Context, zone Zone, recordID string) error
}

// Repository defines SQLite persistence for DNS providers.
type Repository interface {
	List(ctx context.Context) ([]DNSProvider, error)
	Get(ctx context.Context, id string) (*DNSProvider, error)
	Create(ctx context.Context, p DNSProvider) error
	Update(ctx context.Context, p DNSProvider) error
	Delete(ctx context.Context, id string) error
}
