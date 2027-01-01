package actions

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
)

func buildWorkloadsDeploymentsActions(deps Deps) []Action {
	return []Action{
		{
			Name:          "deployments_list",
			Category:      "deployments",
			Description:   "List deployment history for a service (config snapshots redacted).",
			InputSchema:   objSchema(map[string]any{"serviceId": strProp("Service ID")}, "serviceId"),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string `json:"serviceId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				existing, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil || existing == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, existing.ProjectID); err != nil {
					return nil, err
				}
				list, err := deps.Services.ListDeployments(ctx, existing.ID)
				if err != nil {
					return nil, err
				}
				for i := range list {
					list[i].ConfigSnapshot = ""
				}
				return map[string]any{"deployments": list}, nil
			},
		},
		{
			Name:        "deployment_logs",
			Category:    "deployments",
			Description: "Retrieve redacted build/rollout logs for a deployment ID.",
			InputSchema: objSchema(map[string]any{
				"deploymentId": strProp("Deployment ID"),
				"tail":         intProp("Optional trailing line count (max 2000; omit for full logs)"),
			}, "deploymentId"),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					DeploymentID string `json:"deploymentId"`
					Tail         int    `json:"tail"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				dep, err := deps.Services.GetDeployment(ctx, strings.TrimSpace(in.DeploymentID))
				if err != nil || dep == nil {
					return nil, errors.New("deployment not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, dep.ProjectID); err != nil {
					return nil, err
				}
				logs, err := deps.Services.GetDeploymentLogs(ctx, dep.ID)
				if err != nil {
					return nil, err
				}
				secrets := collectSecretValues(ctx, deps, dep.ServiceID)
				text := RedactText(logs, secrets)
				if in.Tail > 0 {
					tail := in.Tail
					if tail > 2000 {
						tail = 2000
					}
					text = lastNLogLines(text, tail)
				}
				return map[string]any{
					"deploymentId": dep.ID,
					"serviceId":    dep.ServiceID,
					"status":       dep.Status,
					"logs":         text,
				}, nil
			},
		},
		{
			Name:        "service_logs",
			Category:    "deployments",
			Description: "Retrieve redacted container stdout/stderr or systemd journal logs for a service.",
			InputSchema: objSchema(map[string]any{
				"serviceId":   strProp("Service ID"),
				"containerId": strProp("Optional container name or ID (for container source)"),
				"source":      enumProp("Log source", "container", "journal"),
				"tail":        intProp("Number of trailing lines (default 200)"),
			}, "serviceId"),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID   string `json:"serviceId"`
					ContainerID string `json:"containerId"`
					Source      string `json:"source"`
					Tail        int    `json:"tail"`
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
				tail := in.Tail
				if tail <= 0 {
					tail = 200
				}
				if tail > 2000 {
					tail = 2000
				}
				secrets := collectSecretValues(ctx, deps, svc.ID)
				if strings.EqualFold(in.Source, "journal") {
					out, err := deps.Services.GetServiceJournal(ctx, svc.ID, tail)
					if err != nil {
						return nil, err
					}
					return map[string]any{"serviceId": svc.ID, "source": "journal", "logs": RedactText(out, secrets)}, nil
				}
				target := strings.TrimSpace(in.ContainerID)
				containers, listErr := deps.Runtime.GetContainers(ctx)
				if listErr == nil {
					resolved, _, resolveErr := resolveServiceLogContainer(svc.ID, target, containers)
					if resolveErr != nil {
						return nil, resolveErr
					}
					target = resolved
				} else if target == "" {
					target = svc.ID
				}
				out, err := deps.Runtime.GetContainerLogsWithOptions(ctx, target, tail, true)
				if err != nil {
					return nil, err
				}
				return map[string]any{"serviceId": svc.ID, "containerId": target, "source": "container", "logs": RedactText(out, secrets)}, nil
			},
		},
	}
}
