package dns

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// AuditRecorder records DNS provider mutations.
type AuditRecorder interface {
	Record(ctx context.Context, action, actor, target, category, ip, status string) error
}

// Service manages vendor-agnostic DNS providers and domain record synchronization.
type Service struct {
	repo   Repository
	audit  AuditRecorder
	client *http.Client
}

// NewService constructs a DNS provider Service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// SetAuditRecorder configures optional audit logging.
func (s *Service) SetAuditRecorder(ar AuditRecorder) {
	s.audit = ar
}

// SetHTTPClient overrides the outbound HTTP client (used in tests).
func (s *Service) SetHTTPClient(c *http.Client) {
	s.client = c
}

// ProviderInput holds create/update payload data for a DNS provider.
type ProviderInput struct {
	Name         string            `json:"name"`
	ProviderType string            `json:"providerType"`
	Credentials  map[string]string `json:"credentials"`
	Config       map[string]string `json:"config"`
}

// List returns all DNS providers with credentials omitted from JSON serialization.
func (s *Service) List(ctx context.Context) ([]DNSProvider, error) {
	if s.repo == nil {
		return []DNSProvider{}, nil
	}
	return s.repo.List(ctx)
}

// ListSummaries returns minimal non-secret provider metadata for domain selectors.
func (s *Service) ListSummaries(ctx context.Context) ([]ProviderSummary, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProviderSummary, 0, len(list))
	for _, p := range list {
		out = append(out, ProviderSummary{ID: p.ID, Name: p.Name, ProviderType: p.ProviderType})
	}
	return out, nil
}

// Get retrieves one DNS provider by ID.
func (s *Service) Get(ctx context.Context, id string) (*DNSProvider, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	return s.repo.Get(ctx, strings.TrimSpace(id))
}

// Create validates and stores a new DNS provider.
func (s *Service) Create(ctx context.Context, in ProviderInput) (*DNSProvider, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, errors.New("provider name is required")
	}
	pt := strings.ToLower(strings.TrimSpace(in.ProviderType))
	if !ValidProviderType(pt) {
		return nil, fmt.Errorf("unsupported provider type %q", in.ProviderType)
	}
	if _, err := NewAdapter(pt, in.Credentials, in.Config, s.client); err != nil {
		return nil, err
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	p := DNSProvider{
		ID:             "dns-" + hex.EncodeToString(b),
		Name:           name,
		ProviderType:   pt,
		Credentials:    in.Credentials,
		Config:         in.Config,
		HasCredentials: len(in.Credentials) > 0,
	}
	if err := s.repo.Create(ctx, p); err != nil {
		return nil, err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "dns_provider.create", "admin", p.ID, "credentials", "", "success")
	}
	return s.repo.Get(ctx, p.ID)
}

// Update modifies a DNS provider, preserving stored credentials when omitted or blank.
func (s *Service) Update(ctx context.Context, id string, in ProviderInput) (*DNSProvider, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	existing, err := s.repo.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("dns provider not found")
	}
	if name := strings.TrimSpace(in.Name); name != "" {
		existing.Name = name
	}
	if pt := strings.ToLower(strings.TrimSpace(in.ProviderType)); pt != "" {
		if !ValidProviderType(pt) {
			return nil, fmt.Errorf("unsupported provider type %q", in.ProviderType)
		}
		existing.ProviderType = pt
	}
	if in.Config != nil {
		existing.Config = in.Config
	}
	if len(in.Credentials) > 0 {
		merged := make(map[string]string, len(existing.Credentials)+len(in.Credentials))
		for k, v := range existing.Credentials {
			merged[k] = v
		}
		for k, v := range in.Credentials {
			if strings.TrimSpace(v) != "" {
				merged[k] = v
			}
		}
		existing.Credentials = merged
	}
	if _, err := NewAdapter(existing.ProviderType, existing.Credentials, existing.Config, s.client); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, *existing); err != nil {
		return nil, err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "dns_provider.update", "admin", existing.ID, "credentials", "", "success")
	}
	return s.repo.Get(ctx, existing.ID)
}

// Delete removes a DNS provider configuration.
func (s *Service) Delete(ctx context.Context, id string) error {
	if s.repo == nil {
		return errors.New("repository not initialized")
	}
	id = strings.TrimSpace(id)
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "dns_provider.delete", "admin", id, "credentials", "", "success")
	}
	return nil
}

// TestConnection verifies credentials against the provider API.
func (s *Service) TestConnection(ctx context.Context, id string) error {
	p, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if p == nil {
		return errors.New("dns provider not found")
	}
	adapter, err := NewAdapter(p.ProviderType, p.Credentials, p.Config, s.client)
	if err != nil {
		return err
	}
	return adapter.Validate(ctx)
}

// ListZones returns zones available under the configured provider.
func (s *Service) ListZones(ctx context.Context, id string) ([]Zone, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errors.New("dns provider not found")
	}
	adapter, err := NewAdapter(p.ProviderType, p.Credentials, p.Config, s.client)
	if err != nil {
		return nil, err
	}
	return adapter.ListZones(ctx)
}

func matchZoneForHost(zones []Zone, hostname string) (Zone, bool) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	var best Zone
	found := false
	for _, z := range zones {
		zn := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(z.Name)), ".")
		if zn == "" {
			continue
		}
		if host == zn || strings.HasSuffix(host, "."+zn) {
			if !found || len(zn) > len(best.Name) {
				best = z
				found = true
			}
		}
	}
	return best, found
}

// SyncDomainRecord creates or updates a DNS record for hostname under providerID.
func (s *Service) SyncDomainRecord(ctx context.Context, providerID, hostname, targetIP, recordType string, proxied bool) (string, error) {
	p, err := s.Get(ctx, providerID)
	if err != nil {
		return "", err
	}
	if p == nil {
		return "", errors.New("dns provider not found")
	}
	adapter, err := NewAdapter(p.ProviderType, p.Credentials, p.Config, s.client)
	if err != nil {
		return "", err
	}
	zones, err := adapter.ListZones(ctx)
	if err != nil {
		return "", fmt.Errorf("list zones: %w", err)
	}
	zone, ok := matchZoneForHost(zones, hostname)
	if !ok {
		return "", fmt.Errorf("no matching DNS zone found for %q", hostname)
	}
	if recordType == "" {
		recordType = "A"
		if strings.Contains(targetIP, ":") {
			recordType = "AAAA"
		}
	}
	return adapter.UpsertRecord(ctx, zone, Record{
		Type:    recordType,
		Name:    strings.TrimSpace(hostname),
		Content: strings.TrimSpace(targetIP),
		TTL:     defaultTTL,
		Proxied: proxied && p.ProviderType == string(ProviderCloudflare),
	})
}

// DeleteDomainRecord removes a previously synced DNS record for hostname.
func (s *Service) DeleteDomainRecord(ctx context.Context, providerID, hostname, recordID string) error {
	if strings.TrimSpace(providerID) == "" || strings.TrimSpace(recordID) == "" {
		return nil
	}
	p, err := s.Get(ctx, providerID)
	if err != nil || p == nil {
		return err
	}
	adapter, err := NewAdapter(p.ProviderType, p.Credentials, p.Config, s.client)
	if err != nil {
		return err
	}
	zones, err := adapter.ListZones(ctx)
	if err != nil {
		return fmt.Errorf("list zones: %w", err)
	}
	zone, ok := matchZoneForHost(zones, hostname)
	if !ok {
		return fmt.Errorf("no matching DNS zone found for %q", hostname)
	}
	return adapter.DeleteRecord(ctx, zone, recordID)
}
