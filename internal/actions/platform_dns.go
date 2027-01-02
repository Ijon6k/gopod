package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/dns"
)

func buildPlatformDNSActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "dns_providers_manage",
			Category:    "domains",
			Description: "Manage vendor-agnostic DNS providers (cloudflare, hetzner, digitalocean, porkbun, route53, webhook). list/zones require canManageDomains; mutations require admin.",
			InputSchema: objSchema(map[string]any{
				"action":       enumProp("Action to run", "list", "create", "update", "delete", "test", "zones"),
				"id":           strProp("DNS provider ID (for update/delete/test/zones)"),
				"name":         strProp("Display name (for create/update)"),
				"providerType": enumProp("Provider type", "cloudflare", "hetzner", "digitalocean", "porkbun", "route53", "webhook"),
				"credentials":  map[string]any{"type": "object", "description": "Provider credentials map (encrypted at rest, never echoed back)"},
				"config":       map[string]any{"type": "object", "description": "Non-secret provider config (e.g. region, url, authHeader)"},
			}, "action"),
			Permission: auth.PermissionManageDomains,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if deps.DNS == nil {
					return nil, errors.New("dns service unavailable")
				}
				var in struct {
					Action       string            `json:"action"`
					ID           string            `json:"id"`
					Name         string            `json:"name"`
					ProviderType string            `json:"providerType"`
					Credentials  map[string]string `json:"credentials"`
					Config       map[string]string `json:"config"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				act := strings.ToLower(strings.TrimSpace(in.Action))
				switch act {
				case "list":
					if caller.User != nil && caller.User.IsAdmin() && !caller.IsProjectScopedToken() {
						list, err := deps.DNS.List(ctx)
						if err != nil {
							return nil, err
						}
						return map[string]any{"providers": list}, nil
					}
					summaries, err := deps.DNS.ListSummaries(ctx)
					if err != nil {
						return nil, err
					}
					return map[string]any{"providers": summaries}, nil
				case "zones":
					if strings.TrimSpace(in.ID) == "" {
						return nil, fmt.Errorf("%w: id is required", ErrBadInput)
					}
					zones, err := deps.DNS.ListZones(ctx, in.ID)
					if err != nil {
						return nil, err
					}
					return map[string]any{"zones": zones}, nil
				case "create", "update", "delete", "test":
					if caller.User == nil || !caller.User.IsAdmin() || caller.IsProjectScopedToken() {
						return nil, fmt.Errorf("%w: administrator privileges required", ErrForbidden)
					}
					switch act {
					case "create":
						return deps.DNS.Create(ctx, dns.ProviderInput{
							Name:         in.Name,
							ProviderType: in.ProviderType,
							Credentials:  in.Credentials,
							Config:       in.Config,
						})
					case "update":
						if strings.TrimSpace(in.ID) == "" {
							return nil, fmt.Errorf("%w: id is required", ErrBadInput)
						}
						return deps.DNS.Update(ctx, in.ID, dns.ProviderInput{
							Name:         in.Name,
							ProviderType: in.ProviderType,
							Credentials:  in.Credentials,
							Config:       in.Config,
						})
					case "delete":
						if strings.TrimSpace(in.ID) == "" {
							return nil, fmt.Errorf("%w: id is required", ErrBadInput)
						}
						if err := deps.DNS.Delete(ctx, in.ID); err != nil {
							return nil, err
						}
						return map[string]any{"deleted": true, "id": in.ID}, nil
					case "test":
						if strings.TrimSpace(in.ID) == "" {
							return nil, fmt.Errorf("%w: id is required", ErrBadInput)
						}
						if err := deps.DNS.TestConnection(ctx, in.ID); err != nil {
							return map[string]any{"ok": false, "error": err.Error()}, nil
						}
						return map[string]any{"ok": true}, nil
					}
				default:
					return nil, fmt.Errorf("%w: unsupported action %q", ErrBadInput, in.Action)
				}
				return nil, nil
			},
		},
	}
}
