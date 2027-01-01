package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/services"
)

func buildWorkloadsServices2Actions(deps Deps) []Action {
	return []Action{
		{
			Name:        "service_validate",
			Category:    "services",
			Description: "Validate a Compose, Quadlet, or Kubernetes Pod draft without deploying, or validate a stored service configuration.",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Optional existing service ID to validate with its stored configuration"),
				"type":      enumProp("Draft type (auto infers from serviceId or content)", "auto", "compose", "quadlet", "kubernetes"),
				"content":   strProp("Draft manifest/unit content"),
			}),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string `json:"serviceId"`
					Type      string `json:"type"`
					Content   string `json:"content"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if deps.Services == nil {
					return nil, errors.New("services service unavailable")
				}
				kind := strings.ToLower(strings.TrimSpace(in.Type))
				content := in.Content
				var svc *services.Service
				if sid := strings.TrimSpace(in.ServiceID); sid != "" {
					got, err := deps.Services.GetService(ctx, sid)
					if err != nil || got == nil {
						return nil, errors.New("service not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, got.ProjectID); err != nil {
						return nil, err
					}
					svc = got
					if kind == "" || kind == "auto" {
						switch svc.Type {
						case "compose":
							kind = "compose"
						case "quadlet":
							kind = "quadlet"
						case "pod":
							kind = "kubernetes"
						default:
							kind = "quadlet"
						}
					}
					if strings.TrimSpace(content) == "" {
						switch kind {
						case "compose":
							content = svc.ComposeYaml
						case "quadlet":
							if svc.QuadletConfig != "" {
								content = svc.QuadletConfig
							} else {
								files, valid, output, dryRun, err := deps.Services.PreviewQuadletWithMode(ctx, svc.ID)
								if err != nil {
									return nil, err
								}
								return map[string]any{"serviceId": svc.ID, "type": "quadlet", "valid": valid, "files": files, "output": output, "dryRunMode": dryRun}, nil
							}
						case "kubernetes":
							content = svc.ComposeYaml
						}
					}
				}
				if kind == "" || kind == "auto" {
					rim := strings.TrimSpace(content)
					if strings.Contains(rim, "apiVersion:") && strings.Contains(rim, "kind:") {
						kind = "kubernetes"
					} else if strings.HasPrefix(rim, "services:") {
						kind = "compose"
					} else if strings.Contains(rim, "[Container]") || strings.Contains(rim, "[Pod]") || strings.Contains(rim, "[Unit]") {
						kind = "quadlet"
					} else {
						kind = "compose"
					}
				}
				if strings.TrimSpace(content) == "" {
					return nil, fmt.Errorf("%w: content or serviceId is required", ErrBadInput)
				}
				switch kind {
				case "compose":
					res := services.ValidateComposeManifest(ctx, content)
					return map[string]any{"type": res.Type, "valid": res.Valid, "errors": res.Errors, "warnings": res.Warnings, "workloads": res.Workloads, "volumes": res.Volumes}, nil
				case "kubernetes", "pod":
					res := services.ValidateKubernetesPodManifest(ctx, content)
					return map[string]any{"type": res.Type, "valid": res.Valid, "errors": res.Errors, "warnings": res.Warnings, "workloads": res.Workloads, "volumes": res.Volumes}, nil
				case "quadlet":
					valid, output, dryRun, err := deps.Services.ValidateQuadletWithMode(ctx, content, nil)
					if err != nil {
						return nil, err
					}
					return map[string]any{"type": "quadlet", "valid": valid, "output": output, "dryRunMode": dryRun}, nil
				default:
					return nil, fmt.Errorf("%w: type must be auto, compose, quadlet, or kubernetes", ErrBadInput)
				}
			},
		},
	}
}
