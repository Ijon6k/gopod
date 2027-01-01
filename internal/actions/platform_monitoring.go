package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
)

func buildPlatformMonitoringActions(deps Deps) []Action {
	return []Action{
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
	}
}
