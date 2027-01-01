package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
)

func buildPlatformAuditActions(deps Deps) []Action {
	return []Action{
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
	}
}
