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
				"dnsProviderId":   strProp("Optional DNS provider ID for record sync"),
				"autoSyncDns":     boolProp("Upsert DNS record at provider"),
				"dnsTargetIp":     strProp("Optional target IP override for DNS sync"),
				"dnsProxied":      boolProp("Enable Cloudflare proxy flag when syncing"),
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
				var in struct {
					ID            string `json:"id"`
					ProjectID     string `json:"projectId"`
					ServiceID     string `json:"serviceId"`
					DNSProviderID string `json:"dnsProviderId"`
					AutoSyncDNS   bool   `json:"autoSyncDns"`
					DNSTargetIP   string `json:"dnsTargetIp"`
					DNSProxied    bool   `json:"dnsProxied"`
				}
				_ = decodeArgs(raw, &in)
				if in.DNSProviderID != "" {
					d.DNSProviderID = in.DNSProviderID
					d.DNSProxied = in.DNSProxied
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
					if d.DNSProviderID == "" {
						d.DNSProviderID = existing.DNSProviderID
						d.DNSRecordID = existing.DNSRecordID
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
				if in.AutoSyncDNS && saved.DNSProviderID != "" {
					if syncErr := deps.Ingress.SyncDomainDNS(ctx, saved, in.DNSTargetIP); syncErr != nil {
						return nil, fmt.Errorf("domain saved, but DNS sync failed: %w", syncErr)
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
			InputSchema:   objSchema(map[string]any{"domainId": strProp("Domain ID to delete"), "deleteDnsRecord": boolProp("Also delete synced DNS record at provider (default false)")}, "domainId"),
			Permission:    auth.PermissionManageDomains,
			RiskLevel:     RiskDestructive,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					DomainID        string `json:"domainId"`
					DeleteDNSRecord bool   `json:"deleteDnsRecord"`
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
				if err := deps.Ingress.DeleteDomainWithOptions(ctx, existing.ID, in.DeleteDNSRecord); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": true, "domainId": existing.ID}, nil
			},
		},
		{
			Name:        "domains_maintenance",
			Category:    "domains",
			Description: "Enable or disable HTTP 503 maintenance mode for a domain with optional custom static HTML.",
			InputSchema: objSchema(map[string]any{
				"domainId": strProp("Domain ID"),
				"enabled":  boolProp("Enable (true) or disable (false) maintenance mode"),
				"html":     strProp("Optional custom static HTML page (empty string resets to default)"),
			}, "domainId", "enabled"),
			Permission:    auth.PermissionManageDomains,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					DomainID string  `json:"domainId"`
					Enabled  bool    `json:"enabled"`
					HTML     *string `json:"html"`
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
				if deps.Access != nil && caller.User != nil && !caller.User.IsAdmin() {
					allowed, err := deps.Access.CanAccessService(ctx, caller.User.ID, existing.ProjectID, existing.ServiceID)
					if err != nil || !allowed {
						return nil, fmt.Errorf("%w: access to domain service denied", ErrForbidden)
					}
				}
				return deps.Ingress.SetDomainMaintenance(ctx, existing.ID, in.Enabled, in.HTML)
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
		{
			Name:        "traffic_summary",
			Category:    "domains",
			Description: "Summarize Caddy reverse proxy traffic metrics and recent access logs with optional host, status, time range, and search filters.",
			InputSchema: objSchema(map[string]any{
				"host":             strProp("Optional hostname filter"),
				"statusGroup":      enumProp("Optional HTTP status group", "2xx", "3xx", "4xx", "5xx"),
				"timeRange":        enumProp("Optional time range", "1h", "24h", "7d"),
				"search":           strProp("Optional path/host/IP substring filter"),
				"limit":            intProp("Max log entries to return (default 25, max 100)"),
				"excludeDashboard": boolProp("Exclude GOPOD dashboard polling requests (default true)"),
			}),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if deps.Ingress == nil {
					return nil, errors.New("ingress service unavailable")
				}
				var in struct {
					Host             string `json:"host"`
					StatusGroup      string `json:"statusGroup"`
					TimeRange        string `json:"timeRange"`
					Search           string `json:"search"`
					Limit            int    `json:"limit"`
					ExcludeDashboard *bool  `json:"excludeDashboard"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				limit := in.Limit
				if limit <= 0 {
					limit = 25
				}
				if limit > 100 {
					limit = 100
				}
				excludeDash := true
				if in.ExcludeDashboard != nil {
					excludeDash = *in.ExcludeDashboard
				}
				hostFilter := strings.ToLower(strings.TrimSpace(in.Host))
				filter := ingress.TrafficFilter{
					StatusGroup:      strings.TrimSpace(in.StatusGroup),
					TimeRange:        strings.TrimSpace(in.TimeRange),
					Search:           strings.TrimSpace(in.Search),
					Limit:            limit,
					ExcludeDashboard: excludeDash,
				}
				restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
				if !restricted && hostFilter == "" {
					requests := deps.Ingress.GetTrafficRequests(filter)
					metrics := deps.Ingress.GetTrafficMetrics(filter)
					return map[string]any{"metrics": metrics, "requests": requests}, nil
				}
				allowedHosts := map[string]bool{}
				if restricted {
					if doms, err := deps.Ingress.ListDomains(ctx, ""); err == nil {
						for _, d := range doms {
							if allowed[d.ProjectID] && d.Hostname != "" {
								allowedHosts[strings.ToLower(strings.TrimSpace(d.Hostname))] = true
							}
						}
					}
				}
				filter.Limit = 500
				all := deps.Ingress.GetTrafficRequests(filter)
				scoped := make([]ingress.AccessLogItem, 0, len(all))
				var s23, s4, s5 int
				var durSum float64
				for _, item := range all {
					h := strings.ToLower(strings.TrimSpace(item.Host))
					if idx := strings.IndexByte(h, ':'); idx > 0 {
						h = h[:idx]
					}
					if hostFilter != "" && h != hostFilter {
						continue
					}
					if restricted && !allowedHosts[h] {
						continue
					}
					if len(scoped) < limit {
						scoped = append(scoped, item)
					}
					if item.Status >= 200 && item.Status < 400 {
						s23++
					} else if item.Status >= 400 && item.Status < 500 {
						s4++
					} else if item.Status >= 500 {
						s5++
					}
					durSum += item.DurationMs
				}
				total := s23 + s4 + s5
				metrics := ingress.TrafficMetrics{SuccessRate: 100.0}
				if total > 0 {
					metrics.TotalRequests = total
					metrics.Error4xx = s4
					metrics.Error5xx = s5
					metrics.SuccessRate = float64(s23) / float64(total) * 100.0
					metrics.AvgLatency = durSum / float64(total)
				}
				return map[string]any{"metrics": metrics, "requests": scoped}, nil
			},
		},
		{
			Name:        "uptime_status",
			Category:    "domains",
			Description: "List domain uptime probe status, or fetch transition incidents for one domainId.",
			InputSchema: objSchema(map[string]any{
				"projectId": strProp("Optional project ID filter"),
				"domainId":  strProp("Optional domain ID to return incident history"),
				"limit":     intProp("Max incident rows to return (default 25)"),
			}),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ProjectID string `json:"projectId"`
					DomainID  string `json:"domainId"`
					Limit     int    `json:"limit"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if did := strings.TrimSpace(in.DomainID); did != "" {
					dom, err := deps.Ingress.GetDomain(ctx, did)
					if err != nil {
						return nil, err
					}
					if dom == nil {
						return nil, errors.New("domain not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, dom.ProjectID); err != nil {
						return nil, err
					}
					incidents, err := deps.Ingress.ListDomainUptimeIncidents(ctx, did, in.Limit)
					if err != nil {
						return nil, err
					}
					return map[string]any{"domain": dom, "incidents": incidents}, nil
				}
				pid := strings.TrimSpace(in.ProjectID)
				if pid != "" {
					if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
						return nil, err
					}
				}
				domains, err := deps.Ingress.ListDomains(ctx, pid)
				if err != nil {
					return nil, err
				}
				restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
				out := make([]ingress.DomainUptime, 0, len(domains))
				for _, d := range domains {
					if restricted && !allowed[d.ProjectID] {
						continue
					}
					if d.Uptime != nil {
						out = append(out, *d.Uptime)
					} else {
						st := "unknown"
						if d.MaintenanceEnabled {
							st = "maintenance"
						}
						out = append(out, ingress.DomainUptime{DomainID: d.ID, Status: st})
					}
				}
				return map[string]any{"uptime": out}, nil
			},
		},
	}
}
