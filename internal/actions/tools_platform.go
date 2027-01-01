package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/credentials"
	"github.com/ijon6k/gopod/internal/ingress"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/storage"
)

func buildPlatformActions(deps Deps) []Action {
	return []Action{
		// ── Domains & Ingress (4) ──────────────────────────────────────────────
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

		// ── Runtime & Monitoring (3) ───────────────────────────────────────────
		{
			Name:        "runtime_inventory",
			Category:    "runtime",
			Description: "List Podman runtime inventory: containers, images, volumes, networks, pods, or quadlets.",
			InputSchema: objSchema(map[string]any{
				"kind": enumProp("Resource kind", "containers", "images", "volumes", "networks", "pods", "quadlets"),
			}, "kind"),
			Permission: auth.PermissionAccessRuntime,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, _ Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Kind string `json:"kind"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Kind)) {
				case "containers":
					items, err := deps.Runtime.GetContainers(ctx)
					return map[string]any{"kind": "containers", "items": items}, err
				case "images":
					items, err := deps.Runtime.GetImages(ctx)
					return map[string]any{"kind": "images", "items": items}, err
				case "volumes":
					items, err := deps.Runtime.GetVolumes(ctx)
					return map[string]any{"kind": "volumes", "items": items}, err
				case "networks":
					items, err := deps.Runtime.GetNetworksInventory(ctx)
					return map[string]any{"kind": "networks", "items": items}, err
				case "pods":
					items, err := deps.Runtime.GetPods(ctx)
					return map[string]any{"kind": "pods", "items": items}, err
				case "quadlets":
					items, err := deps.Runtime.ListQuadlets(ctx)
					return map[string]any{"kind": "quadlets", "items": items}, err
				default:
					return nil, fmt.Errorf("%w: unsupported kind %q", ErrBadInput, in.Kind)
				}
			},
		},
		{
			Name:        "runtime_action",
			Category:    "runtime",
			Description: "Run a lifecycle action (start, stop, restart, remove) on a Podman container, pod, image, volume, or network.",
			InputSchema: objSchema(map[string]any{
				"kind":   enumProp("Target resource kind", "container", "pod", "image", "volume", "network"),
				"id":     strProp("Container ID/name, pod ID/name, image ID, volume name, or network name"),
				"action": enumProp("Action to run", "start", "stop", "restart", "remove"),
				"force":  boolProp("Force removal when applicable"),
			}, "kind", "id", "action"),
			Permission: auth.PermissionControlRuntime,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot run cluster-wide runtime mutations", ErrForbidden)
				}
				var in struct {
					Kind   string `json:"kind"`
					ID     string `json:"id"`
					Action string `json:"action"`
					Force  bool   `json:"force"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				id := strings.TrimSpace(in.ID)
				if id == "" {
					return nil, fmt.Errorf("%w: id is required", ErrBadInput)
				}
				var err error
				switch strings.ToLower(strings.TrimSpace(in.Kind)) {
				case "container":
					switch strings.ToLower(in.Action) {
					case "start":
						err = deps.Runtime.StartContainer(ctx, id)
					case "stop":
						err = deps.Runtime.StopContainer(ctx, id)
					case "restart":
						err = deps.Runtime.RestartContainer(ctx, id)
					case "remove":
						err = deps.Runtime.DeleteContainer(ctx, id, in.Force)
					default:
						return nil, fmt.Errorf("%w: invalid container action %q", ErrBadInput, in.Action)
					}
				case "pod":
					switch strings.ToLower(in.Action) {
					case "start":
						err = deps.Runtime.StartPod(ctx, id)
					case "stop":
						err = deps.Runtime.StopPod(ctx, id)
					case "restart":
						err = deps.Runtime.RestartPod(ctx, id)
					case "remove":
						err = deps.Runtime.DeletePod(ctx, id, in.Force)
					default:
						return nil, fmt.Errorf("%w: invalid pod action %q", ErrBadInput, in.Action)
					}
				case "image":
					if strings.ToLower(in.Action) != "remove" {
						return nil, fmt.Errorf("%w: image only supports remove", ErrBadInput)
					}
					err = deps.Runtime.RemoveImage(ctx, id, in.Force)
				case "volume":
					if strings.ToLower(in.Action) != "remove" {
						return nil, fmt.Errorf("%w: volume only supports remove", ErrBadInput)
					}
					err = deps.Runtime.DeleteVolume(ctx, id, in.Force)
				case "network":
					if strings.ToLower(in.Action) != "remove" {
						return nil, fmt.Errorf("%w: network only supports remove", ErrBadInput)
					}
					err = deps.Runtime.RemoveNetwork(ctx, id)
				default:
					return nil, fmt.Errorf("%w: unsupported kind %q", ErrBadInput, in.Kind)
				}
				if err != nil {
					return nil, err
				}
				return map[string]any{"success": true, "kind": in.Kind, "id": id, "action": in.Action}, nil
			},
		},
		{
			Name:        "monitoring_summary",
			Category:    "monitoring",
			Description: "Query monitoring metrics for host resources, container stats, or Podman disk usage.",
			InputSchema: objSchema(map[string]any{
				"scope":    enumProp("Metric scope", "host", "service", "storage_df"),
				"targetId": strProp("Service ID when scope is service"),
				"range":    strProp("Optional history range: 1h, 6h, 24h, 7d"),
			}, "scope"),
			Permission: auth.PermissionViewMonitoring,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Scope    string `json:"scope"`
					TargetID string `json:"targetId"`
					Range    string `json:"range"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				rng := in.Range
				if rng == "" {
					rng = "1h"
				}
				switch strings.ToLower(strings.TrimSpace(in.Scope)) {
				case "host":
					info, err := deps.Runtime.GetSystemInfo(ctx)
					if err != nil {
						return nil, err
					}
					stats, _ := deps.Runtime.GetContainerStats(ctx)
					return map[string]any{"scope": "host", "system": info, "containerStats": stats}, nil
				case "service":
					if strings.TrimSpace(in.TargetID) == "" {
						return nil, fmt.Errorf("%w: targetId is required for scope=service", ErrBadInput)
					}
					svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.TargetID))
					if err != nil || svc == nil {
						return nil, errors.New("service not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
						return nil, err
					}
					history, err := deps.Runtime.QueryMetricsHistory(ctx, "service", svc.ID, rng)
					if err != nil {
						return nil, err
					}
					return map[string]any{"scope": "service", "serviceId": svc.ID, "range": rng, "samples": history}, nil
				case "storage_df":
					df, err := deps.Runtime.GetDiskUsage(ctx)
					if err != nil {
						return nil, err
					}
					return map[string]any{"scope": "storage_df", "usage": df}, nil
				default:
					return nil, fmt.Errorf("%w: scope must be host, service, or storage_df", ErrBadInput)
				}
			},
		},

		// ── Storage, Backups & GC (3) ──────────────────────────────────────────
		{
			Name:        "backups_manage",
			Category:    "storage",
			Description: "Manage volume backups and snapshots: list, create, delete, or restore.",
			InputSchema: objSchema(map[string]any{
				"action":        enumProp("Backup action", "list", "create", "delete", "restore"),
				"projectId":     strProp("Project ID (for list/create)"),
				"serviceId":     strProp("Optional service ID (for create)"),
				"volumeName":    strProp("Volume name (for create)"),
				"snapshotId":    strProp("Snapshot ID (for delete/restore)"),
				"destinationId": strProp("Optional remote S3 destination ID (for create)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action        string `json:"action"`
					ProjectID     string `json:"projectId"`
					ServiceID     string `json:"serviceId"`
					VolumeName    string `json:"volumeName"`
					SnapshotID    string `json:"snapshotId"`
					DestinationID string `json:"destinationId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					pid := strings.TrimSpace(in.ProjectID)
					if pid != "" {
						if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
							return nil, err
						}
					}
					list, err := deps.Storage.ListSnapshots(ctx, pid)
					if err != nil {
						return nil, err
					}
					restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
					if !restricted {
						return map[string]any{"snapshots": list}, nil
					}
					out := make([]storage.VolumeSnapshot, 0, len(list))
					for _, s := range list {
						if allowed[s.ProjectID] {
							out = append(out, s)
						}
					}
					return map[string]any{"snapshots": out}, nil
				case "create":
					if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
						return nil, err
					}
					return deps.Storage.CreateSnapshot(ctx, storage.VolumeSnapshot{
						ProjectID:     strings.TrimSpace(in.ProjectID),
						ServiceID:     strings.TrimSpace(in.ServiceID),
						VolumeName:    strings.TrimSpace(in.VolumeName),
						DestinationID: strings.TrimSpace(in.DestinationID),
					})
				case "delete":
					snap, err := deps.Storage.GetSnapshot(ctx, strings.TrimSpace(in.SnapshotID))
					if err != nil || snap == nil {
						return nil, errors.New("snapshot not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.DeleteSnapshot(ctx, snap.ID); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "snapshotId": snap.ID}, nil
				case "restore":
					snap, err := deps.Storage.GetSnapshot(ctx, strings.TrimSpace(in.SnapshotID))
					if err != nil || snap == nil {
						return nil, errors.New("snapshot not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.RestoreSnapshot(ctx, snap.ID); err != nil {
						return nil, err
					}
					return map[string]any{"restored": true, "snapshotId": snap.ID}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, delete, or restore", ErrBadInput)
				}
			},
		},
		{
			Name:        "backup_verify",
			Category:    "storage",
			Description: "Verify a snapshot's remote S3 mirror: checks object existence, remote size vs recorded metadata, and returns ETag.",
			InputSchema: objSchema(map[string]any{
				"snapshotId": strProp("Snapshot ID to verify"),
			}, "snapshotId"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					SnapshotID string `json:"snapshotId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				id := strings.TrimSpace(in.SnapshotID)
				if id == "" {
					return nil, fmt.Errorf("%w: snapshotId is required", ErrBadInput)
				}
				if deps.Storage == nil {
					return nil, errors.New("storage service unavailable")
				}
				snap, err := deps.Storage.GetSnapshot(ctx, id)
				if err != nil {
					return nil, err
				}
				if snap == nil {
					return nil, errors.New("snapshot not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
					return nil, err
				}
				return deps.Storage.VerifySnapshotRemote(ctx, id)
			},
		},
		{
			Name:        "backup_destinations",
			Category:    "storage",
			Description: "Manage remote S3-compatible backup destinations (AWS S3, Cloudflare R2, RustFS, MinIO): list, create, test, or delete.",
			InputSchema: objSchema(map[string]any{
				"action":         enumProp("Destination action", "list", "create", "test", "delete"),
				"destinationId":  strProp("Destination ID (for test/delete)"),
				"name":           strProp("Display name (for create)"),
				"endpoint":       strProp("S3 endpoint URL, e.g. https://s3.example.com (for create)"),
				"region":         strProp("S3 region, default us-east-1 (for create)"),
				"bucket":         strProp("Target bucket name (for create)"),
				"prefix":         strProp("Optional object key prefix (for create)"),
				"accessKey":      strProp("S3 access key ID (for create)"),
				"secretKey":      strProp("S3 secret access key (for create)"),
				"forcePathStyle": boolProp("Use path-style URLs for self-hosted S3/RustFS/MinIO (for create)"),
			}, "action"),
			Permission: auth.PermissionManageBackups,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action         string `json:"action"`
					DestinationID  string `json:"destinationId"`
					Name           string `json:"name"`
					Endpoint       string `json:"endpoint"`
					Region         string `json:"region"`
					Bucket         string `json:"bucket"`
					Prefix         string `json:"prefix"`
					AccessKey      string `json:"accessKey"`
					SecretKey      string `json:"secretKey"`
					ForcePathStyle bool   `json:"forcePathStyle"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot manage global backup destinations", ErrForbidden)
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					dests, err := deps.Storage.ListDestinations(ctx)
					if err != nil {
						return nil, err
					}
					return map[string]any{"destinations": dests}, nil
				case "create":
					created, err := deps.Storage.CreateDestination(ctx, storage.BackupDestination{
						Name:      in.Name,
						Endpoint:  in.Endpoint,
						Region:    in.Region,
						Bucket:    in.Bucket,
						Prefix:    in.Prefix,
						AccessKey: in.AccessKey,
						SecretKey: in.SecretKey,
						PathStyle: in.ForcePathStyle,
					})
					if err != nil {
						return nil, err
					}
					return created, nil
				case "test":
					id := strings.TrimSpace(in.DestinationID)
					if id == "" {
						return nil, fmt.Errorf("%w: destinationId is required", ErrBadInput)
					}
					if err := deps.Storage.TestDestination(ctx, id, ""); err != nil {
						return map[string]any{"ok": false, "destinationId": id, "error": err.Error()}, nil //nolint:nilerr // structured probe failure result
					}
					return map[string]any{"ok": true, "destinationId": id}, nil
				case "delete":
					id := strings.TrimSpace(in.DestinationID)
					if id == "" {
						return nil, fmt.Errorf("%w: destinationId is required", ErrBadInput)
					}
					if err := deps.Storage.DeleteDestination(ctx, id); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "destinationId": id}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, test, or delete", ErrBadInput)
				}
			},
		},
		{
			Name:        "backup_schedules",
			Category:    "storage",
			Description: "Manage automated cron backup schedules for volumes, databases (db:postgres, etc.), or system:gopod: list, create, toggle, or delete.",
			InputSchema: objSchema(map[string]any{
				"action":         enumProp("Schedule action", "list", "create", "toggle", "delete"),
				"scheduleId":     strProp("Schedule ID (for toggle/delete)"),
				"projectId":      strProp("Project ID (for list/create)"),
				"serviceId":      strProp("Optional service ID (required for db:<engine> schedules)"),
				"volumeName":     strProp("Target volume name, system:gopod, or db:<engine> (for create)"),
				"cron":           strProp("5-field cron expression, e.g. '0 2 * * *' (for create)"),
				"label":          strProp("Human-readable label (for create)"),
				"retentionCount": intProp("Number of snapshots to retain (default 7)"),
				"destinationId":  strProp("Optional S3 destination ID for automatic remote mirroring"),
				"enabled":        boolProp("Whether the schedule starts enabled (default true)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action         string `json:"action"`
					ScheduleID     string `json:"scheduleId"`
					ProjectID      string `json:"projectId"`
					ServiceID      string `json:"serviceId"`
					VolumeName     string `json:"volumeName"`
					Cron           string `json:"cron"`
					Label          string `json:"label"`
					RetentionCount int    `json:"retentionCount"`
					DestinationID  string `json:"destinationId"`
					Enabled        *bool  `json:"enabled"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					pid := strings.TrimSpace(in.ProjectID)
					if pid != "" {
						if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
							return nil, err
						}
					}
					list, err := deps.Storage.ListSchedules(ctx, pid)
					if err != nil {
						return nil, err
					}
					restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
					if !restricted {
						return map[string]any{"schedules": list}, nil
					}
					out := make([]storage.VolumeSchedule, 0, len(list))
					for _, sc := range list {
						if allowed[sc.ProjectID] {
							out = append(out, sc)
						}
					}
					return map[string]any{"schedules": out}, nil
				case "create":
					if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
						return nil, err
					}
					enabled := true
					if in.Enabled != nil {
						enabled = *in.Enabled
					}
					return deps.Storage.CreateSchedule(ctx, storage.VolumeSchedule{
						ProjectID:      strings.TrimSpace(in.ProjectID),
						ServiceID:      strings.TrimSpace(in.ServiceID),
						VolumeName:     strings.TrimSpace(in.VolumeName),
						Cron:           strings.TrimSpace(in.Cron),
						Label:          strings.TrimSpace(in.Label),
						RetentionCount: in.RetentionCount,
						DestinationID:  strings.TrimSpace(in.DestinationID),
						Enabled:        enabled,
					})
				case "toggle":
					sched, err := deps.Storage.GetSchedule(ctx, strings.TrimSpace(in.ScheduleID))
					if err != nil || sched == nil {
						return nil, errors.New("schedule not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, sched.ProjectID); err != nil {
						return nil, err
					}
					return deps.Storage.ToggleSchedule(ctx, sched.ID)
				case "delete":
					sched, err := deps.Storage.GetSchedule(ctx, strings.TrimSpace(in.ScheduleID))
					if err != nil || sched == nil {
						return nil, errors.New("schedule not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, sched.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.DeleteSchedule(ctx, sched.ID); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "scheduleId": sched.ID}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, toggle, or delete", ErrBadInput)
				}
			},
		},
		{
			Name:        "db_backup_restore",
			Category:    "storage",
			Description: "Run a logical database dump (pg_dump/mysqldump/mongodump/redis) with optional S3 mirroring, or restore a saved DB dump snapshot.",
			InputSchema: objSchema(map[string]any{
				"action":        enumProp("Database backup action", "dump", "restore"),
				"projectId":     strProp("Project ID (for dump)"),
				"serviceId":     strProp("Service ID (for dump, or target service for restore)"),
				"containerName": strProp("Optional container name override (useful for multi-container Compose/Quadlet stacks)"),
				"engine":        enumProp("Database engine (for dump)", "postgres", "mysql", "mariadb", "mongodb", "redis"),
				"database":      strProp("Database name"),
				"username":      strProp("Database username"),
				"password":      strProp("Database password (optional if present in service env)"),
				"destinationId": strProp("Optional S3 destination ID to mirror the dump remotely"),
				"snapshotId":    strProp("Saved snapshot ID (for restore)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action        string `json:"action"`
					ProjectID     string `json:"projectId"`
					ServiceID     string `json:"serviceId"`
					ContainerName string `json:"containerName"`
					Engine        string `json:"engine"`
					Database      string `json:"database"`
					Username      string `json:"username"`
					Password      string `json:"password"`
					DestinationID string `json:"destinationId"`
					SnapshotID    string `json:"snapshotId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "dump":
					if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
						return nil, err
					}
					return deps.Storage.CreateDatabaseDump(ctx, storage.DatabaseDumpRequest{
						ProjectID:     strings.TrimSpace(in.ProjectID),
						ServiceID:     strings.TrimSpace(in.ServiceID),
						ContainerName: strings.TrimSpace(in.ContainerName),
						Engine:        strings.TrimSpace(in.Engine),
						Database:      strings.TrimSpace(in.Database),
						Username:      strings.TrimSpace(in.Username),
						Password:      in.Password,
						DestinationID: strings.TrimSpace(in.DestinationID),
					})
				case "restore":
					snap, err := deps.Storage.GetSnapshot(ctx, strings.TrimSpace(in.SnapshotID))
					if err != nil || snap == nil {
						return nil, errors.New("snapshot not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.RestoreSnapshotWithOptions(ctx, snap.ID, storage.DatabaseRestoreRequest{
						ServiceID:     strings.TrimSpace(in.ServiceID),
						ContainerName: strings.TrimSpace(in.ContainerName),
						Database:      strings.TrimSpace(in.Database),
						Username:      strings.TrimSpace(in.Username),
						Password:      in.Password,
					}); err != nil {
						return nil, err
					}
					return map[string]any{"restored": true, "snapshotId": snap.ID}, nil
				default:
					return nil, fmt.Errorf("%w: action must be dump or restore", ErrBadInput)
				}
			},
		},
		{
			Name:        "storage_gc",
			Category:    "storage",
			Description: "Preview reclaimable storage artifacts or run garbage collection safely.",
			InputSchema: objSchema(map[string]any{
				"mode":           enumProp("GC mode", "preview", "run"),
				"includeVolumes": boolProp("Include orphaned volumes when running GC"),
			}, "mode"),
			Permission: auth.PermissionControlRuntime,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Mode           string `json:"mode"`
					IncludeVolumes bool   `json:"includeVolumes"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Mode)) {
				case "preview":
					return deps.Services.GCPreview(ctx)
				case "run":
					if caller.IsProjectScopedToken() {
						return nil, fmt.Errorf("%w: project-scoped tokens cannot run cluster-wide garbage collection", ErrForbidden)
					}
					return deps.Services.RunGC(ctx, services.GCScopeAll, in.IncludeVolumes, nil)
				default:
					return nil, fmt.Errorf("%w: mode must be preview or run", ErrBadInput)
				}
			},
		},
		{
			Name:        "system_health",
			Category:    "system",
			Description: "Check GOPOD control-plane health, Podman socket status, and running version.",
			InputSchema: objSchema(nil),
			Permission:  auth.PermissionViewMonitoring,
			RiskLevel:   RiskRead,
			Run: func(_ context.Context, _ Caller, _ json.RawMessage) (any, error) {
				socketOK := false
				socketPath := ""
				if deps.Runtime != nil {
					socketOK = deps.Runtime.PingSocket()
					socketPath = deps.Runtime.SocketPath()
				}
				status := "healthy"
				if !socketOK {
					status = "degraded"
				}
				return map[string]any{
					"status":           status,
					"version":          deps.Version,
					"podmanSocket":     socketPath,
					"podman_socket_ok": socketOK,
				}, nil
			},
		},

		// ── Credentials & Audit (2) ────────────────────────────────────────────
		{
			Name:        "credentials_list",
			Category:    "credentials",
			Description: "List configured SSH keys, Git tokens, container registries, secrets, and GitHub Apps (metadata only, no secret values).",
			InputSchema: objSchema(nil),
			Permission:  auth.PermissionViewMonitoring,
			RiskLevel:   RiskRead,
			Run: func(ctx context.Context, _ Caller, _ json.RawMessage) (any, error) {
				out := map[string]any{}
				if deps.Credentials != nil {
					if keys, err := deps.Credentials.ListSSHKeys(ctx); err == nil {
						meta := make([]map[string]any, 0, len(keys))
						for _, k := range keys {
							meta = append(meta, map[string]any{"id": k.ID, "name": k.Name, "type": k.Type, "fingerprint": k.Fingerprint, "createdAt": formatTimeISO(k.CreatedAt)})
						}
						out["sshKeys"] = meta
					}
					if tokens, err := deps.Credentials.ListGitTokens(ctx); err == nil {
						meta := make([]map[string]any, 0, len(tokens))
						for _, t := range tokens {
							meta = append(meta, map[string]any{"id": t.ID, "name": t.Name, "provider": t.Provider, "username": t.Username, "createdAt": formatTimeISO(t.CreatedAt)})
						}
						out["gitTokens"] = meta
					}
					if regs, err := deps.Credentials.ListRegistries(ctx); err == nil {
						meta := make([]map[string]any, 0, len(regs))
						for _, reg := range regs {
							meta = append(meta, map[string]any{"id": reg.ID, "name": reg.Name, "url": reg.URL, "username": reg.Username, "createdAt": formatTimeISO(reg.CreatedAt)})
						}
						out["registries"] = meta
					}
					if secs, err := deps.Credentials.ListSecrets(ctx); err == nil {
						meta := make([]map[string]any, 0, len(secs))
						for _, s := range secs {
							meta = append(meta, map[string]any{"id": s.ID, "name": s.Name, "driver": s.Driver, "createdAt": formatTimeISO(s.CreatedAt)})
						}
						out["secrets"] = meta
					}
				}
				if deps.GitHubApps != nil {
					if apps, err := deps.GitHubApps.List(ctx); err == nil {
						meta := make([]map[string]any, 0, len(apps))
						for _, a := range apps {
							meta = append(meta, map[string]any{"id": a.ID, "name": a.Name, "slug": a.Slug, "ownerLogin": a.OwnerLogin, "installationId": a.InstallationID})
						}
						out["githubApps"] = meta
					}
				}
				return out, nil
			},
		},
		{
			Name:        "credentials_manage",
			Category:    "credentials",
			Description: "Create, rotate, or delete SSH keys, Git tokens, container registries, or Podman secrets. Responses are metadata-only and never include secret values.",
			InputSchema: objSchema(map[string]any{
				"action":      enumProp("Credential action", "create", "rotate", "delete"),
				"kind":        enumProp("Credential kind", "sshKey", "gitToken", "registry", "secret"),
				"id":          strProp("Credential ID (required for rotate/delete)"),
				"name":        strProp("Credential name"),
				"publicKey":   strProp("SSH public key (optional; pair with privateKey)"),
				"privateKey":  strProp("SSH private key PEM (optional; if omitted a keypair is generated)"),
				"provider":    strProp("Git provider: github, gitlab, gitea, or custom"),
				"username":    strProp("Git/registry username"),
				"url":         strProp("Registry URL"),
				"token":       strProp("Git access token or registry token"),
				"secretValue": strProp("Podman secret value"),
				"driver":      strProp("Podman secret driver (default file)"),
			}, "action", "kind"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: false,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot manage global credentials", ErrForbidden)
				}
				if deps.Credentials == nil {
					return nil, errors.New("credentials service unavailable")
				}
				var in struct {
					Action      string `json:"action"`
					Kind        string `json:"kind"`
					ID          string `json:"id"`
					Name        string `json:"name"`
					PublicKey   string `json:"publicKey"`
					PrivateKey  string `json:"privateKey"`
					Provider    string `json:"provider"`
					Username    string `json:"username"`
					URL         string `json:"url"`
					Token       string `json:"token"`
					SecretValue string `json:"secretValue"`
					Driver      string `json:"driver"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				action := strings.ToLower(strings.TrimSpace(in.Action))
				kind := strings.TrimSpace(in.Kind)
				switch kind {
				case "sshKey", "gitToken", "registry", "secret":
				default:
					return nil, fmt.Errorf("%w: kind must be sshKey, gitToken, registry, or secret", ErrBadInput)
				}
				create := func(name string) (map[string]any, error) {
					name = strings.TrimSpace(name)
					switch kind {
					case "sshKey":
						if name == "" {
							return nil, fmt.Errorf("%w: name is required", ErrBadInput)
						}
						if (strings.TrimSpace(in.PublicKey) == "") != (strings.TrimSpace(in.PrivateKey) == "") {
							return nil, fmt.Errorf("%w: publicKey and privateKey must be provided together", ErrBadInput)
						}
						var key credentials.SSHKey
						if strings.TrimSpace(in.PublicKey) != "" {
							key = credentials.SSHKey{Name: name, PublicKey: in.PublicKey, PrivateKey: in.PrivateKey}
						} else {
							generated, err := deps.Credentials.GenerateSSHKeyPair(ctx, name)
							if err != nil {
								return nil, err
							}
							key = *generated
						}
						saved, err := deps.Credentials.CreateSSHKey(ctx, key)
						if err != nil {
							return nil, err
						}
						return credentialSSHKeyMeta(*saved, true), nil
					case "gitToken":
						saved, err := deps.Credentials.CreateGitToken(ctx, credentials.GitToken{
							Name: name, Provider: in.Provider, Username: in.Username, Token: in.Token,
						})
						if err != nil {
							return nil, err
						}
						return credentialGitTokenMeta(*saved), nil
					case "registry":
						saved, err := deps.Credentials.CreateRegistry(ctx, credentials.ContainerRegistry{
							Name: name, URL: in.URL, Username: in.Username, Token: in.Token,
						})
						if err != nil {
							return nil, err
						}
						return credentialRegistryMeta(*saved), nil
					default:
						saved, err := deps.Credentials.CreateSecret(ctx, credentials.Secret{
							Name: name, Value: in.SecretValue, Driver: in.Driver,
						})
						if err != nil {
							return nil, err
						}
						return credentialSecretMeta(*saved), nil
					}
				}
				deleteByID := func(id string) error {
					switch kind {
					case "sshKey":
						return deps.Credentials.DeleteSSHKey(ctx, id)
					case "gitToken":
						return deps.Credentials.DeleteGitToken(ctx, id)
					case "registry":
						return deps.Credentials.DeleteRegistry(ctx, id)
					default:
						return deps.Credentials.DeleteSecret(ctx, id)
					}
				}
				findName := func(id string) (string, bool) {
					switch kind {
					case "sshKey":
						keys, err := deps.Credentials.ListSSHKeys(ctx)
						if err == nil {
							for _, k := range keys {
								if k.ID == id {
									return k.Name, true
								}
							}
						}
					case "gitToken":
						tokens, err := deps.Credentials.ListGitTokens(ctx)
						if err == nil {
							for _, t := range tokens {
								if t.ID == id {
									return t.Name, true
								}
							}
						}
					case "registry":
						regs, err := deps.Credentials.ListRegistries(ctx)
						if err == nil {
							for _, r := range regs {
								if r.ID == id {
									return r.Name, true
								}
							}
						}
					case "secret":
						secs, err := deps.Credentials.ListSecrets(ctx)
						if err == nil {
							for _, s := range secs {
								if s.ID == id {
									return s.Name, true
								}
							}
						}
					}
					return "", false
				}
				switch action {
				case "create":
					return create(in.Name)
				case "delete":
					id := strings.TrimSpace(in.ID)
					if id == "" {
						return nil, fmt.Errorf("%w: id is required", ErrBadInput)
					}
					if err := deleteByID(id); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "kind": kind, "id": id}, nil
				case "rotate":
					id := strings.TrimSpace(in.ID)
					if id == "" {
						return nil, fmt.Errorf("%w: id is required", ErrBadInput)
					}
					oldName, ok := findName(id)
					if !ok {
						return nil, errors.New("credential not found")
					}
					name := strings.TrimSpace(in.Name)
					if name == "" {
						name = oldName
					}
					// Preserve existing credential metadata when rotating with only a new secret.
					switch kind {
					case "gitToken":
						if old, err := deps.Credentials.GetGitToken(ctx, id); err == nil && old != nil {
							if in.Provider == "" {
								in.Provider = old.Provider
							}
							if in.Username == "" {
								in.Username = old.Username
							}
						}
					case "registry":
						if old, err := deps.Credentials.GetRegistry(ctx, id); err == nil && old != nil {
							if in.URL == "" {
								in.URL = old.URL
							}
							if in.Username == "" {
								in.Username = old.Username
							}
						}
					case "secret":
						if secs, err := deps.Credentials.ListSecrets(ctx); err == nil {
							for _, sec := range secs {
								if sec.ID == id && in.Driver == "" {
									in.Driver = sec.Driver
								}
							}
						}
					}
					// Podman secret names must be unique in the daemon store, so
					// rotate in place removes the old secret before creating the new.
					if kind == "secret" && name == oldName {
						if err := deleteByID(id); err != nil {
							return nil, err
						}
						return create(name)
					}
					created, err := create(name)
					if err != nil {
						return nil, err
					}
					if err := deleteByID(id); err != nil {
						if newID, _ := created["id"].(string); newID != "" {
							_ = deleteByID(newID)
						}
						return nil, err
					}
					return created, nil
				default:
					return nil, fmt.Errorf("%w: action must be create, rotate, or delete", ErrBadInput)
				}
			},
		},
		{
			Name:        "audit_query",
			Category:    "audit",
			Description: "Query security audit logs or operational activity logs with action/actor/status/time filters and offset pagination.",
			InputSchema: objSchema(map[string]any{
				"source":    enumProp("Log stream", "audit", "activity"),
				"category":  strProp("Optional category filter (for audit source)"),
				"action":    strProp("Optional exact action filter, e.g. mcp.backups_manage"),
				"actor":     strProp("Optional actor substring filter (for audit source)"),
				"status":    strProp("Optional status filter, e.g. success, failure, denied"),
				"from":      strProp("Optional start time (RFC3339 or YYYY-MM-DD, audit source)"),
				"to":        strProp("Optional end time (RFC3339 or YYYY-MM-DD, audit source)"),
				"projectId": strProp("Optional project filter (for activity source)"),
				"serviceId": strProp("Optional service filter (for activity source)"),
				"limit":     intProp("Max entries (default 50, max 200)"),
				"offset":    intProp("Pagination offset (default 0)"),
			}),
			Permission: auth.PermissionViewActivity,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Source    string `json:"source"`
					Category  string `json:"category"`
					Action    string `json:"action"`
					Actor     string `json:"actor"`
					Status    string `json:"status"`
					From      string `json:"from"`
					To        string `json:"to"`
					ProjectID string `json:"projectId"`
					ServiceID string `json:"serviceId"`
					Limit     int    `json:"limit"`
					Offset    int    `json:"offset"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				limit := in.Limit
				if limit <= 0 {
					limit = 50
				}
				if limit > 200 {
					limit = 200
				}
				offset := in.Offset
				if offset < 0 {
					offset = 0
				}
				if strings.EqualFold(in.Source, "activity") {
					if strings.TrimSpace(in.ProjectID) != "" {
						if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
							return nil, err
						}
					}
					if strings.TrimSpace(in.ProjectID) == "" && caller.IsProjectScopedToken() {
						return nil, fmt.Errorf("%w: project-scoped tokens must specify an allowed projectId for activity queries", ErrForbidden)
					}
					items, total, err := deps.Activity.ListActivity(ctx, in.ProjectID, in.ServiceID, in.Action, in.Status, limit, offset)
					if err != nil {
						return nil, err
					}
					return map[string]any{
						"source":  "activity",
						"total":   total,
						"limit":   limit,
						"offset":  offset,
						"hasMore": offset+len(items) < total,
						"entries": items,
					}, nil
				}
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot query cluster-wide audit logs", ErrForbidden)
				}
				if deps.Audit == nil {
					return nil, errors.New("audit service unavailable")
				}
				items, total, err := deps.Audit.ListFiltered(ctx, audit.ListFilter{
					Category: in.Category,
					Action:   in.Action,
					Actor:    in.Actor,
					Status:   in.Status,
					From:     in.From,
					To:       in.To,
					Limit:    limit,
					Offset:   offset,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"source":  "audit",
					"total":   total,
					"limit":   limit,
					"offset":  offset,
					"hasMore": offset+len(items) < total,
					"entries": items,
				}, nil
			},
		},

		// ── Repository Source Access (1) ───────────────────────────────────────
		{
			Name:        "repo_read",
			Category:    "repository",
			Description: "Read repository source through the configured GitHub App (read-only): mode=apps lists configured GitHub Apps, mode=repos lists accessible (including private) repositories, mode=branches lists branches, mode=compose lists Compose manifest paths in a repo ref, mode=tree lists files, mode=file returns file content. appId defaults to the sole configured GitHub App.",
			InputSchema: objSchema(map[string]any{
				"mode":  enumProp("Read mode (default file)", "apps", "file", "tree", "repos", "branches", "compose"),
				"appId": strProp("Optional GitHub App ID (defaults when only one app is configured)"),
				"owner": strProp("Repository owner (required for file/tree/branches/compose)"),
				"repo":  strProp("Repository name (required for file/tree/branches/compose)"),
				"path":  strProp("File path within the repository (for mode=file)"),
				"ref":   strProp("Optional branch, tag, or commit SHA (defaults to HEAD)"),
			}),
			Permission: auth.PermissionCreateServices,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Mode  string `json:"mode"`
					AppID string `json:"appId"`
					Owner string `json:"owner"`
					Repo  string `json:"repo"`
					Path  string `json:"path"`
					Ref   string `json:"ref"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if deps.GitHubApps == nil {
					return nil, errors.New("github app service unavailable")
				}
				mode := strings.ToLower(strings.TrimSpace(in.Mode))
				if mode == "" {
					mode = "file"
				}
				if mode == "apps" {
					apps, err := deps.GitHubApps.List(ctx)
					if err != nil {
						return nil, err
					}
					out := make([]map[string]any, 0, len(apps))
					for _, a := range apps {
						out = append(out, map[string]any{
							"id":             a.ID,
							"name":           a.Name,
							"slug":           a.Slug,
							"appId":          a.AppID,
							"ownerLogin":     a.OwnerLogin,
							"installationId": a.InstallationID,
							"connected":      a.Connected,
							"htmlUrl":        a.HTMLURL,
							"installUrl":     a.InstallURL,
							"createdAt":      formatTimeISO(a.CreatedAt),
						})
					}
					return map[string]any{"mode": "apps", "apps": out}, nil
				}
				appID := strings.TrimSpace(in.AppID)
				if appID == "" {
					apps, err := deps.GitHubApps.List(ctx)
					if err != nil {
						return nil, err
					}
					switch len(apps) {
					case 0:
						return nil, errors.New("no GitHub App is configured")
					case 1:
						appID = apps[0].ID
					default:
						ids := make([]string, 0, len(apps))
						for _, a := range apps {
							ids = append(ids, a.ID+"="+a.Name)
						}
						return nil, fmt.Errorf("%w: multiple GitHub Apps configured (%s); pass appId", ErrBadInput, strings.Join(ids, ", "))
					}
				}
				switch mode {
				case "repos":
					repos, err := deps.GitHubApps.ListRepositories(ctx, appID)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "repos", "appId": appID, "repositories": repos}, nil
				case "branches":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=branches", ErrBadInput)
					}
					branches, err := deps.GitHubApps.ListBranches(ctx, appID, in.Owner, in.Repo)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "branches", "appId": appID, "owner": in.Owner, "repo": in.Repo, "branches": branches}, nil
				case "compose":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=compose", ErrBadInput)
					}
					tree, err := deps.GitHubApps.GetRepositoryTree(ctx, appID, in.Owner, in.Repo, in.Ref)
					if err != nil {
						return nil, err
					}
					paths := make([]string, 0)
					for _, entry := range tree.Entries {
						if entry.Type != "" && entry.Type != "blob" && entry.Type != "file" {
							continue
						}
						if isComposeManifestPath(entry.Path) {
							paths = append(paths, entry.Path)
						}
					}
					sort.Strings(paths)
					return map[string]any{
						"mode":         "compose",
						"appId":        appID,
						"owner":        in.Owner,
						"repo":         in.Repo,
						"ref":          tree.Ref,
						"truncated":    tree.Truncated,
						"composeFiles": paths,
					}, nil
				case "tree":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=tree", ErrBadInput)
					}
					tree, err := deps.GitHubApps.GetRepositoryTree(ctx, appID, in.Owner, in.Repo, in.Ref)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "tree", "appId": appID, "owner": in.Owner, "repo": in.Repo, "tree": tree}, nil
				case "file":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=file", ErrBadInput)
					}
					if strings.TrimSpace(in.Path) == "" {
						return nil, fmt.Errorf("%w: path is required for mode=file", ErrBadInput)
					}
					file, err := deps.GitHubApps.GetRepositoryFile(ctx, appID, in.Owner, in.Repo, in.Path, in.Ref)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "file", "appId": appID, "owner": in.Owner, "repo": in.Repo, "file": file}, nil
				default:
					return nil, fmt.Errorf("%w: mode must be apps, file, tree, repos, branches, or compose", ErrBadInput)
				}
			},
		},
	}
}
