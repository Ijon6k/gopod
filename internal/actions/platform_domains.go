package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/ingress"
)

func buildPlatformDomainsActions(deps Deps) []Action {
	return []Action{
		{
			Name:          "domains_list",
			Category:      "domains",
			Description:   "List configured ingress domains, optionally filtered by projectId.",
			InputSchema:   objSchema(map[string]any{"projectId": strProp("Optional project ID filter")}),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ProjectID string `json:"projectId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				pid := strings.TrimSpace(in.ProjectID)
				if pid != "" {
					if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
						return nil, err
					}
				}
				list, err := deps.Ingress.ListDomains(ctx, pid)
				if err != nil {
					return nil, err
				}
				restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
				if !restricted {
					return map[string]any{"domains": list}, nil
				}
				out := make([]ingress.Domain, 0, len(list))
				for _, d := range list {
					if allowed[d.ProjectID] {
						out = append(out, d)
					}
				}
				return map[string]any{"domains": out}, nil
			},
		},
		{
			Name:        "domains_upsert",
			Category:    "domains",
			Description: "Create or update a reverse proxy domain route.",
			InputSchema: objSchema(map[string]any{
				"id":              strProp("Existing domain ID to update (omit to create)"),
				"projectId":       strProp("Owning project ID"),
				"serviceId":       strProp("Target service ID"),
				"targetContainer": strProp("Optional compose/pod container target name"),
				"hostname":        strProp("Public hostname (e.g. app.example.com)"),
				"containerPort":   intProp("Target container port"),
				"tls":             boolProp("Enable automatic HTTPS/TLS"),
				"httpsRedirect":   boolProp("Redirect HTTP to HTTPS"),
				"pathPrefix":      strProp("Path prefix (default /)"),
				"stripPathPrefix": boolProp("Strip path prefix before forwarding"),
				"websocket":       boolProp("Enable WebSocket forwarding"),
				"cors":            boolProp("Enable CORS headers"),
				"hsts":            boolProp("Enable HSTS header"),
			}, "projectId", "serviceId", "hostname"),
			Permission:    auth.PermissionManageDomains,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var d ingress.Domain
				if err := decodeArgs(raw, &d); err != nil {
					return nil, err
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, d.ProjectID); err != nil {
					return nil, err
				}
				if d.ContainerPort <= 0 {
					d.ContainerPort = 80
				}
				if d.PathPrefix == "" {
					d.PathPrefix = "/"
				}
				var saved *ingress.Domain
				if strings.TrimSpace(d.ID) != "" {
					existing, err := deps.Ingress.GetDomain(ctx, d.ID)
					if err != nil || existing == nil {
						return nil, errors.New("domain not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, existing.ProjectID); err != nil {
						return nil, err
					}
					saved, err = deps.Ingress.UpdateDomain(ctx, d)
					if err != nil {
						return nil, err
					}
				} else {
					var err error
					saved, err = deps.Ingress.CreateDomain(ctx, d)
					if err != nil {
						return nil, err
					}
				}
				// Resolve DNS immediately so Cloudflare/valid records do not stay
				// stuck in "pending" until an explicit revalidate call.
				rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				if reval, rerr := deps.Ingress.RevalidateDomain(rctx, saved.ID); rerr == nil && reval != nil {
					return reval, nil
				}
				return saved, nil
			},
		},
		{
			Name:          "domains_delete",
			Category:      "domains",
			Description:   "Delete an ingress domain route and reconcile Caddy.",
			InputSchema:   objSchema(map[string]any{"domainId": strProp("Domain ID to delete")}, "domainId"),
			Permission:    auth.PermissionManageDomains,
			RiskLevel:     RiskDestructive,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					DomainID string `json:"domainId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				existing, err := deps.Ingress.GetDomain(ctx, strings.TrimSpace(in.DomainID))
				if err != nil || existing == nil {
					return nil, errors.New("domain not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, existing.ProjectID); err != nil {
					return nil, err
				}
				if err := deps.Ingress.DeleteDomain(ctx, existing.ID); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": true, "domainId": existing.ID}, nil
			},
		},
		{
			Name:        "domains_revalidate_dns",
			Category:    "domains",
			Description: "Revalidate DNS A-record status for a domain and optionally reload Caddy ingress.",
			InputSchema: objSchema(map[string]any{
				"domainId":    strProp("Domain ID to revalidate (optional when only reloading Caddy)"),
				"caddyReload": boolProp("Also trigger Caddy config reconcile and reload"),
			}),
			Permission:    auth.PermissionManageDomains,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					DomainID    string `json:"domainId"`
					CaddyReload bool   `json:"caddyReload"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				result := map[string]any{}
				if strings.TrimSpace(in.DomainID) != "" {
					existing, err := deps.Ingress.GetDomain(ctx, strings.TrimSpace(in.DomainID))
					if err != nil || existing == nil {
						return nil, errors.New("domain not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, existing.ProjectID); err != nil {
						return nil, err
					}
					updated, err := deps.Ingress.RevalidateDomain(ctx, existing.ID)
					if err != nil {
						return nil, err
					}
					result["domain"] = updated
				}
				if in.CaddyReload {
					if err := deps.Ingress.ReloadCaddy(ctx); err != nil {
						return nil, err
					}
					result["caddyReloaded"] = true
				}
				if len(result) == 0 {
					return nil, fmt.Errorf("%w: provide domainId or caddyReload=true", ErrBadInput)
				}
				return result, nil
			},
		},
		{
			Name:        "caddy_config",
			Category:    "domains",
			Description: "Inspect the active/custom Caddyfile, save custom Caddyfile directives (preserved across reconciles), or reload Caddy.",
			InputSchema: objSchema(map[string]any{
				"action":          enumProp("Caddy config action", "get", "set_custom", "reload"),
				"customCaddyfile": strProp("Custom Caddyfile snippet (for set_custom; empty string clears it)"),
			}, "action"),
			Permission: auth.PermissionManageDomains,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot manage global Caddy configuration", ErrForbidden)
				}
				var in struct {
					Action          string `json:"action"`
					CustomCaddyfile string `json:"customCaddyfile"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "get":
					return map[string]any{
						"caddyfile":       deps.Ingress.GetCaddyfile(),
						"customCaddyfile": deps.Ingress.GetCustomCaddyfile(ctx),
					}, nil
				case "set_custom":
					if err := deps.Ingress.SaveCustomCaddyfile(ctx, in.CustomCaddyfile); err != nil {
						return nil, err
					}
					return map[string]any{"saved": true, "reloaded": true}, nil
				case "reload":
					if err := deps.Ingress.ReloadCaddy(ctx); err != nil {
						return nil, err
					}
					return map[string]any{"reloaded": true}, nil
				default:
					return nil, fmt.Errorf("%w: action must be get, set_custom, or reload", ErrBadInput)
				}
			},
		},
	}
}
