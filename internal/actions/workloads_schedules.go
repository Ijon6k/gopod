package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/schedules"
)

func buildScheduleActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "services_schedules",
			Description: "Manage per-service scheduled cron jobs (list, create, update, delete, run). Executes non-interactive argv arrays inside owned service containers; requires explicit canExecContainers permission.",
			Category:    "services",
			InputSchema: objSchema(map[string]any{
				"action":        strProp("One of: list, create, update, delete, run"),
				"serviceId":     strProp("Target service ID"),
				"scheduleId":    strProp("Schedule ID (for update, delete, run)"),
				"name":          strProp("Schedule display name (for create, update)"),
				"cron":          strProp("5-field cron expression, e.g. '0 3 * * *'"),
				"argv":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Command argv array (never a shell string)"},
				"containerName": strProp("Optional target container name for multi-container compose stacks"),
				"timeoutSec":    intProp("Execution timeout in seconds (5-600)"),
				"enabled":       boolProp("Whether the schedule is active"),
			}, "action", "serviceId"),
			Permission:    auth.PermissionExecContainers,
			RiskLevel:     RiskDestructive,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if deps.Schedules == nil {
					return nil, fmt.Errorf("schedules service unavailable")
				}
				var in struct {
					Action        string   `json:"action"`
					ServiceID     string   `json:"serviceId"`
					ScheduleID    string   `json:"scheduleId"`
					Name          string   `json:"name"`
					Cron          string   `json:"cron"`
					Argv          []string `json:"argv"`
					ContainerName string   `json:"containerName"`
					TimeoutSec    int      `json:"timeoutSec"`
					Enabled       *bool    `json:"enabled"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				sid := strings.TrimSpace(in.ServiceID)
				if sid == "" {
					return nil, fmt.Errorf("%w: serviceId is required", ErrBadInput)
				}
				projectID, err := deps.Schedules.ResolveProjectID(ctx, sid)
				if err != nil {
					return nil, fmt.Errorf("%w: service not found", ErrBadInput)
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, projectID); err != nil {
					return nil, err
				}
				actor := "system"
				if caller.User != nil && caller.User.Email != "" {
					actor = caller.User.Email
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					items, err := deps.Schedules.List(ctx, sid)
					if err != nil {
						return nil, err
					}
					return map[string]any{"schedules": items}, nil
				case "create":
					return deps.Schedules.Create(ctx, sid, schedules.CreateRequest{
						Name:          in.Name,
						Cron:          in.Cron,
						Argv:          in.Argv,
						ContainerName: in.ContainerName,
						TimeoutSec:    in.TimeoutSec,
						Enabled:       in.Enabled,
					}, actor, caller.IP)
				case "update":
					if strings.TrimSpace(in.ScheduleID) == "" {
						return nil, fmt.Errorf("%w: scheduleId is required for update", ErrBadInput)
					}
					var req schedules.UpdateRequest
					if in.Name != "" {
						req.Name = &in.Name
					}
					if in.Cron != "" {
						req.Cron = &in.Cron
					}
					if len(in.Argv) > 0 {
						req.Argv = &in.Argv
					}
					if in.ContainerName != "" {
						req.ContainerName = &in.ContainerName
					}
					if in.TimeoutSec > 0 {
						req.TimeoutSec = &in.TimeoutSec
					}
					req.Enabled = in.Enabled
					return deps.Schedules.Update(ctx, sid, strings.TrimSpace(in.ScheduleID), req, actor, caller.IP)
				case "delete":
					if strings.TrimSpace(in.ScheduleID) == "" {
						return nil, fmt.Errorf("%w: scheduleId is required for delete", ErrBadInput)
					}
					if err := deps.Schedules.Delete(ctx, sid, strings.TrimSpace(in.ScheduleID), actor, caller.IP); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "id": in.ScheduleID}, nil
				case "run":
					if strings.TrimSpace(in.ScheduleID) == "" {
						return nil, fmt.Errorf("%w: scheduleId is required for run", ErrBadInput)
					}
					return deps.Schedules.RunNow(ctx, sid, strings.TrimSpace(in.ScheduleID), actor, caller.IP)
				default:
					return nil, fmt.Errorf("%w: unknown schedules action %q", ErrBadInput, in.Action)
				}
			},
		},
	}
}
