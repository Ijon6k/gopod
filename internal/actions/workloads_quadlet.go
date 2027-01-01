package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/quadlet"
	"github.com/ijon6k/gopod/internal/services"
)

func buildWorkloadsQuadletActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "quadlet_preview_validate",
			Category:    "quadlet",
			Description: "Preview generated systemd Quadlet unit files for a service or validate Quadlet unit content.",
			InputSchema: objSchema(map[string]any{
				"mode":      enumProp("Operation mode", "preview", "validate"),
				"serviceId": strProp("Service ID (required for preview)"),
				"content":   strProp("Quadlet INI content (for validate)"),
			}, "mode"),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Mode      string `json:"mode"`
					ServiceID string `json:"serviceId"`
					Content   string `json:"content"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Mode)) {
				case "preview":
					svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
					if err != nil || svc == nil {
						return nil, errors.New("service not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
						return nil, err
					}
					files, valid, output, dryRun, err := deps.Services.PreviewQuadletWithMode(ctx, svc.ID)
					if err != nil {
						return nil, err
					}
					return map[string]any{"serviceId": svc.ID, "files": files, "valid": valid, "output": output, "dryRunMode": dryRun}, nil
				case "validate":
					valid, output, dryRun, err := deps.Services.ValidateQuadletWithMode(ctx, in.Content, nil)
					if err != nil {
						return nil, err
					}
					return map[string]any{"valid": valid, "output": output, "dryRunMode": dryRun}, nil
				default:
					return nil, fmt.Errorf("%w: mode must be preview or validate", ErrBadInput)
				}
			},
		},
		{
			Name:        "quadlet_lifecycle",
			Category:    "quadlet",
			Description: "Manage Quadlet lifecycle for a service: promote, demote, reload, or status.",
			InputSchema: objSchema(map[string]any{
				"action":    enumProp("Quadlet lifecycle action", "promote", "demote", "reload", "status"),
				"serviceId": strProp("Service ID (required for promote, demote, status)"),
			}, "action"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action    string `json:"action"`
					ServiceID string `json:"serviceId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				action := strings.ToLower(strings.TrimSpace(in.Action))
				if action == "reload" {
					if err := deps.Runtime.ReloadQuadlets(ctx); err != nil {
						return nil, err
					}
					return map[string]any{"reloaded": true}, nil
				}
				svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				switch action {
				case "status":
					return deps.Services.GetQuadletStatus(ctx, svc.ID)
				case "demote":
					updated, err := deps.Services.DemoteQuadlet(ctx, svc.ID)
					if err != nil {
						return nil, err
					}
					return services.RedactService(*updated), nil
				case "promote":
					svc.RuntimeTarget = "quadlet"
					svc.Type = "quadlet"
					if err := deps.Services.UpdateService(ctx, *svc); err != nil {
						return nil, err
					}
					dep, err := deps.Services.StartDeploy(ctx, svc.ID, "promote-quadlet")
					if err != nil {
						return nil, err
					}
					dep.ConfigSnapshot = ""
					return dep, nil
				default:
					return nil, fmt.Errorf("%w: action must be promote, demote, reload, or status", ErrBadInput)
				}
			},
		},
		{
			Name:        "pod_membership",
			Category:    "quadlet",
			Description: "Attach or detach a service from a Podman pod.",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Service ID"),
				"action":    enumProp("Membership action", "attach", "detach"),
				"podName":   strProp("Target pod name (required for attach)"),
				"ports": map[string]any{
					"type":        "array",
					"description": "Optional pod port mappings when auto-creating a pod",
					"items":       map[string]any{"type": "string"},
				},
			}, "serviceId", "action"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string   `json:"serviceId"`
					Action    string   `json:"action"`
					PodName   string   `json:"podName"`
					Ports     []string `json:"ports"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "attach":
					if strings.TrimSpace(in.PodName) == "" {
						return nil, fmt.Errorf("%w: podName is required for attach", ErrBadInput)
					}
					updated, err := deps.Services.GroupIntoPod(ctx, svc.ID, in.PodName, true, in.Ports)
					if err != nil {
						return nil, err
					}
					return services.RedactService(*updated), nil
				case "detach":
					updated, err := deps.Services.UngroupFromPod(ctx, svc.ID)
					if err != nil {
						return nil, err
					}
					return services.RedactService(*updated), nil
				default:
					return nil, fmt.Errorf("%w: action must be attach or detach", ErrBadInput)
				}
			},
		},
		{
			Name:        "quadlet_unit_edit",
			Category:    "quadlet",
			Description: "Surgically update or remove a single unit file inside a service's Quadlet bundle without resending all files.",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Service ID"),
				"unitName":  strProp("Unit filename (e.g. codeva-codeva-4fe3db-caddy.container or pod_codeva.pod)"),
				"action":    enumProp("Edit action", "upsert", "delete"),
				"content":   strProp("Full unit file content (required for upsert)"),
			}, "serviceId", "unitName", "action"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string `json:"serviceId"`
					UnitName  string `json:"unitName"`
					Action    string `json:"action"`
					Content   string `json:"content"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				unitName := strings.TrimSpace(in.UnitName)
				if unitName == "" || strings.ContainsAny(unitName, "/\\") {
					return nil, fmt.Errorf("%w: invalid unitName", ErrBadInput)
				}
				svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				files := quadlet.SplitQuadletUnits(svc.QuadletConfig, svc.Name)
				if files == nil {
					files = map[string]string{}
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "upsert":
					if strings.TrimSpace(in.Content) == "" {
						return nil, fmt.Errorf("%w: content is required for upsert", ErrBadInput)
					}
					files[unitName] = strings.TrimSpace(in.Content)
				case "delete":
					delete(files, unitName)
				default:
					return nil, fmt.Errorf("%w: action must be upsert or delete", ErrBadInput)
				}
				// Rebuild sorted bundle so file order stays deterministic.
				names := make([]string, 0, len(files))
				for k := range files {
					names = append(names, k)
				}
				sortStrings(names)
				chunks := make([]string, 0, len(names))
				for _, name := range names {
					body := strings.TrimSpace(files[name])
					if !strings.HasPrefix(body, "# File:") {
						body = fmt.Sprintf("# File: %s\n%s", name, body)
					}
					chunks = append(chunks, body)
				}
				svc.QuadletConfig = strings.Join(chunks, "\n---\n")
				if err := deps.Services.UpdateService(ctx, *svc); err != nil {
					return nil, err
				}
				return map[string]any{"serviceId": svc.ID, "unitName": unitName, "action": in.Action, "unitCount": len(files)}, nil
			},
		},
	}
}
