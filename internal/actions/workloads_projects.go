package actions

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/projects"
	"github.com/ijon6k/gopod/internal/services"
)

func buildWorkloadsProjectsActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "projects_list",
			Category:    "projects",
			Description: "List all accessible projects with health, service counts, and domain counts.",
			InputSchema: objSchema(nil),
			Permission:  auth.PermissionViewMonitoring,
			RiskLevel:   RiskRead,
			Run: func(ctx context.Context, caller Caller, _ json.RawMessage) (any, error) {
				if deps.Projects == nil {
					return nil, errors.New("projects service unavailable")
				}
				list, err := deps.Projects.ListProjects(ctx)
				if err != nil {
					return nil, err
				}
				restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
				out := make([]map[string]any, 0, len(list))
				for _, p := range list {
					if restricted && !allowed[p.ID] {
						continue
					}
					out = append(out, summarizeProject(p))
				}
				return map[string]any{"projects": out}, nil
			},
		},
		{
			Name:          "projects_get",
			Category:      "projects",
			Description:   "Get details of a single project including its services and domains.",
			InputSchema:   objSchema(map[string]any{"projectId": strProp("Project ID")}, "projectId"),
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
				if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
					return nil, err
				}
				p, err := deps.Projects.GetProject(ctx, strings.TrimSpace(in.ProjectID))
				if err != nil {
					return nil, err
				}
				if p == nil {
					return nil, errors.New("project not found")
				}
				for i := range p.Services {
					p.Services[i] = services.RedactService(p.Services[i])
				}
				return p, nil
			},
		},
		{
			Name:        "projects_create",
			Category:    "projects",
			Description: "Create a new project workspace.",
			InputSchema: objSchema(map[string]any{
				"id":          strProp("Optional project slug ID"),
				"name":        strProp("Project display name"),
				"description": strProp("Optional project description"),
			}, "name"),
			Permission: auth.PermissionCreateProjects,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in projects.CreateProjectInput
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				p, err := deps.Projects.CreateProject(ctx, in)
				if err != nil {
					return nil, err
				}
				if caller.User != nil && !caller.User.IsAdmin() && deps.Access != nil {
					_ = deps.Access.GrantProjectAccess(ctx, p.ID, caller.User.ID, "owner")
				}
				return p, nil
			},
		},
		{
			Name:        "projects_update",
			Category:    "projects",
			Description: "Update a project's name or description.",
			InputSchema: objSchema(map[string]any{
				"projectId":   strProp("Project ID to update"),
				"name":        strProp("Updated project name"),
				"description": strProp("Updated project description"),
			}, "projectId"),
			Permission:    auth.PermissionCreateProjects,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if deps.Projects == nil {
					return nil, errors.New("projects service unavailable")
				}
				var in struct {
					ProjectID   string  `json:"projectId"`
					Name        *string `json:"name"`
					Description *string `json:"description"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				id := strings.TrimSpace(in.ProjectID)
				if err := ensureProjectAccess(ctx, caller, deps.Access, id); err != nil {
					return nil, err
				}
				existing, err := deps.Projects.GetProject(ctx, id)
				if err != nil {
					return nil, err
				}
				if existing == nil {
					return nil, errors.New("project not found")
				}
				name := existing.Name
				if in.Name != nil {
					name = *in.Name
				}
				description := existing.Description
				if in.Description != nil {
					description = *in.Description
				}
				return deps.Projects.UpdateProject(ctx, id, name, description)
			},
		},
		{
			Name:          "projects_delete",
			Category:      "projects",
			Description:   "Delete an empty project workspace.",
			InputSchema:   objSchema(map[string]any{"projectId": strProp("Project ID to delete")}, "projectId"),
			Permission:    auth.PermissionDeleteProjects,
			RiskLevel:     RiskDestructive,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ProjectID string `json:"projectId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
					return nil, err
				}
				if err := deps.Projects.DeleteProject(ctx, strings.TrimSpace(in.ProjectID)); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": true, "projectId": in.ProjectID}, nil
			},
		},
		{
			Name:          "projects_env_get",
			Category:      "projects",
			Description:   "Get project-level shared environment variables inherited by all services in the project (secrets masked).",
			InputSchema:   objSchema(map[string]any{"projectId": strProp("Project ID")}, "projectId"),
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
				if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
					return nil, err
				}
				vars, envRaw, err := deps.Projects.GetProjectEnv(ctx, in.ProjectID)
				if err != nil {
					return nil, err
				}
				return projects.RedactProjectEnvMasks(vars, envRaw), nil
			},
		},
		{
			Name:        "projects_env_set",
			Category:    "projects",
			Description: "Set project-level shared environment variables (accepts structured vars array and/or raw .env text). Masked secrets preserve their stored values.",
			InputSchema: objSchema(map[string]any{
				"projectId": strProp("Project ID"),
				"vars": map[string]any{
					"type":        "array",
					"description": "Structured list of {key, value, secret} entries",
				},
				"envRaw": strProp("Optional raw .env content (comments and order preserved)"),
			}, "projectId"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ProjectID string            `json:"projectId"`
					Vars      []services.EnvVar `json:"vars"`
					EnvRaw    string            `json:"envRaw"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
					return nil, err
				}
				vars := in.Vars
				if len(vars) == 0 && strings.TrimSpace(in.EnvRaw) != "" {
					parsed, err := parseEnvFile(in.EnvRaw)
					if err != nil {
						return nil, err
					}
					existing, _, _ := deps.Projects.GetProjectEnv(ctx, in.ProjectID)
					vars = mergeEnvVarsWithSecretFlags(parsed, existing)
				}
				saved, savedRaw, err := deps.Projects.UpdateProjectEnv(ctx, in.ProjectID, vars, in.EnvRaw)
				if err != nil {
					return nil, err
				}
				return projects.RedactProjectEnvMasks(saved, savedRaw), nil
			},
		},
	}
}
