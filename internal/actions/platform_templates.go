package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/templates"
)

var templateSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

func isAdminSession(caller Caller) bool {
	return caller.Token == nil && caller.User != nil && caller.User.IsAdmin()
}

func rejectProjectScopedTemplateMutation(caller Caller) error {
	if caller.Token != nil && strings.TrimSpace(caller.Token.ProjectScope) != "" {
		return fmt.Errorf("%w: project-scoped tokens cannot modify global templates", ErrForbidden)
	}
	return nil
}

func podmanSocketForTemplates(deps Deps) string {
	if deps.PodmanSocketPath != nil {
		return deps.PodmanSocketPath()
	}
	return ""
}

func slugifyTemplateName(name string) string {
	s := strings.Trim(templateSlugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-"), "-")
	if s == "" {
		return "app"
	}
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	return s
}

func buildPlatformTemplatesActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "templates_browse",
			Category:    "templates",
			Description: "Browse the service template catalog (list compact summaries omitting compose YAML, get full details, or preview normalized Podman Compose output).",
			InputSchema: objSchema(map[string]any{
				"action":     enumProp("Read operation", "list", "get", "preview"),
				"templateId": strProp("Template ID (for get or preview)"),
				"category":   strProp("Optional category filter (for list)"),
				"source":     enumProp("Optional source filter (for list)", "builtin", "custom"),
				"origin":     strProp("Optional origin collection filter (for list)"),
				"q":          strProp("Optional search query (for list)"),
				"limit":      intProp("Max templates to return on list (default 25, max 100)"),
				"compose":    strProp("Raw Compose YAML (for preview without templateId)"),
				"env":        map[string]any{"type": "object", "description": "Optional KEY=VALUE overrides for preview"},
			}, "action"),
			Permission: auth.PermissionViewMonitoring,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, _ Caller, raw json.RawMessage) (any, error) {
				if deps.Templates == nil {
					return nil, errors.New("templates store unavailable")
				}
				var in struct {
					Action     string            `json:"action"`
					TemplateID string            `json:"templateId"`
					Category   string            `json:"category"`
					Source     string            `json:"source"`
					Origin     string            `json:"origin"`
					Q          string            `json:"q"`
					Limit      int               `json:"limit"`
					Compose    string            `json:"compose"`
					Env        map[string]string `json:"env"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					items, err := deps.Templates.List(ctx, in.Category, in.Source, in.Q)
					if err != nil {
						return nil, err
					}
					originWant := strings.TrimSpace(in.Origin)
					filtered := make([]templates.Template, 0, len(items))
					for _, t := range items {
						if originWant != "" && !strings.EqualFold(t.Origin, originWant) {
							continue
						}
						filtered = append(filtered, t)
					}
					total := len(filtered)
					limit := in.Limit
					if limit <= 0 {
						limit = 25
					}
					if limit > 100 {
						limit = 100
					}
					if len(filtered) > limit {
						filtered = filtered[:limit]
					}
					summaries := make([]map[string]any, 0, len(filtered))
					for _, t := range filtered {
						envKeys := make([]string, 0, len(t.Env))
						for _, ev := range t.Env {
							if ev.Key != "" {
								envKeys = append(envKeys, ev.Key)
							}
						}
						summaries = append(summaries, map[string]any{
							"id":          t.ID,
							"name":        t.Name,
							"category":    t.Category,
							"source":      t.Source,
							"origin":      t.Origin,
							"description": t.Description,
							"envKeys":     envKeys,
						})
					}
					origins, _ := deps.Templates.ListOrigins(ctx)
					if origins == nil {
						origins = []string{}
					}
					return map[string]any{
						"templates":  summaries,
						"total":      total,
						"categories": append([]string{"All"}, templates.Categories...),
						"origins":    origins,
					}, nil
				case "get":
					id := strings.TrimSpace(in.TemplateID)
					if id == "" {
						return nil, fmt.Errorf("%w: templateId is required for get", ErrBadInput)
					}
					t, err := deps.Templates.Get(ctx, id)
					if errors.Is(err, templates.ErrNotFound) {
						return nil, fmt.Errorf("%w: template not found", ErrBadInput)
					}
					if err != nil {
						return nil, err
					}
					return t, nil
				case "preview":
					compose := in.Compose
					env := map[string]string{}
					if id := strings.TrimSpace(in.TemplateID); id != "" {
						t, err := deps.Templates.Get(ctx, id)
						if errors.Is(err, templates.ErrNotFound) {
							return nil, fmt.Errorf("%w: template not found", ErrBadInput)
						}
						if err != nil {
							return nil, err
						}
						compose = t.Compose
						for _, ev := range t.Env {
							env[ev.Key] = ev.Default
						}
					}
					for k, v := range in.Env {
						env[k] = v
					}
					res, err := templates.Normalize(compose, env, podmanSocketForTemplates(deps))
					if err != nil {
						return nil, fmt.Errorf("%w: %w", ErrBadInput, err)
					}
					return res, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, get, or preview", ErrBadInput)
				}
			},
		},
		{
			Name:        "templates_manage",
			Category:    "templates",
			Description: "Deploy a template into a project or manage the template catalog (create, update, import_url, delete, delete_origin, clear_builtins, restore_builtins).",
			InputSchema: objSchema(map[string]any{
				"action":      enumProp("Template operation", "deploy", "create", "update", "import_url", "delete", "delete_origin", "clear_builtins", "restore_builtins"),
				"templateId":  strProp("Template ID (for deploy, update, delete)"),
				"projectId":   strProp("Target project ID (for deploy)"),
				"name":        strProp("Service name override (for deploy) or template name (for create/update)"),
				"env":         map[string]any{"type": "object", "description": "Environment variable overrides (for deploy)"},
				"deployNow":   boolProp("Trigger deployment immediately after creating the service (default true for deploy)"),
				"url":         strProp("Public JSON catalog URL (for import_url)"),
				"origin":      strProp("Origin collection label (for create/update/import_url/delete_origin)"),
				"category":    strProp("Template category (for create/update)"),
				"description": strProp("Template description (for create/update)"),
				"compose":     strProp("Compose YAML (for create/update)"),
				"notes":       strProp("Optional notes (for create/update)"),
				"iconUrl":     strProp("Optional icon URL (for create/update)"),
			}, "action"),
			Permission:    auth.PermissionCreateServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if deps.Templates == nil {
					return nil, errors.New("templates store unavailable")
				}
				var in struct {
					Action      string            `json:"action"`
					TemplateID  string            `json:"templateId"`
					ProjectID   string            `json:"projectId"`
					Name        string            `json:"name"`
					Env         map[string]string `json:"env"`
					DeployNow   *bool             `json:"deployNow"`
					URL         string            `json:"url"`
					Origin      string            `json:"origin"`
					Category    string            `json:"category"`
					Description string            `json:"description"`
					Compose     string            `json:"compose"`
					Notes       string            `json:"notes"`
					IconURL     string            `json:"iconUrl"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				act := strings.ToLower(strings.TrimSpace(in.Action))
				switch act {
				case "deploy":
					if deps.Services == nil {
						return nil, errors.New("services service unavailable")
					}
					pid := strings.TrimSpace(in.ProjectID)
					tid := strings.TrimSpace(in.TemplateID)
					if pid == "" || tid == "" {
						return nil, fmt.Errorf("%w: projectId and templateId are required for deploy", ErrBadInput)
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
						return nil, err
					}
					tpl, err := deps.Templates.Get(ctx, tid)
					if errors.Is(err, templates.ErrNotFound) {
						return nil, fmt.Errorf("%w: template not found", ErrBadInput)
					}
					if err != nil {
						return nil, err
					}
					envMap := map[string]string{}
					for _, ev := range tpl.Env {
						envMap[ev.Key] = ev.Default
					}
					for k, v := range in.Env {
						envMap[k] = v
					}
					norm, err := templates.Normalize(tpl.Compose, envMap, podmanSocketForTemplates(deps))
					if err != nil {
						return nil, fmt.Errorf("%w: %w", ErrBadInput, err)
					}
					if len(norm.Missing) > 0 {
						return nil, fmt.Errorf("%w: missing required template variables: %s", ErrBadInput, strings.Join(norm.Missing, ", "))
					}
					svcName := strings.TrimSpace(in.Name)
					if svcName == "" {
						svcName = slugifyTemplateName(tpl.Name)
					}
					svcEnv := make([]services.EnvVar, 0, len(tpl.Env))
					seenKeys := map[string]bool{}
					for _, ev := range tpl.Env {
						seenKeys[ev.Key] = true
						svcEnv = append(svcEnv, services.EnvVar{
							Key:    ev.Key,
							Value:  envMap[ev.Key],
							Secret: ev.Secret,
						})
					}
					for k, v := range in.Env {
						if !seenKeys[k] {
							svcEnv = append(svcEnv, services.EnvVar{Key: k, Value: v})
						}
					}
					svc := services.Service{
						ProjectID:   pid,
						Name:        svcName,
						Type:        "compose",
						ComposeYaml: norm.Compose,
						Description: tpl.Description,
						EnvVars:     svcEnv,
					}
					if !isAdminSession(caller) {
						if reason := services.UnsafeWorkloadReason(svc, nil); reason != "" {
							return nil, fmt.Errorf("%w: %s", ErrForbidden, reason)
						}
						svc.RestrictPrivileged = true
					}
					created, err := deps.Services.CreateService(ctx, svc)
					if err != nil {
						return nil, err
					}
					out := map[string]any{
						"serviceId": created.ID,
						"name":      created.Name,
						"projectId": created.ProjectID,
						"warnings":  norm.Warnings,
						"changes":   norm.Changes,
					}
					deployNow := true
					if in.DeployNow != nil {
						deployNow = *in.DeployNow
					}
					if deployNow {
						if !caller.HasPermission(auth.PermissionDeployServices) {
							return nil, fmt.Errorf("%w: missing required permission %s to deploy immediately", ErrForbidden, auth.PermissionDeployServices)
						}
						dep, err := deps.Services.StartDeploy(ctx, created.ID, caller.Source)
						if err != nil {
							out["deployError"] = err.Error()
						} else if dep != nil {
							out["deploymentId"] = dep.ID
						}
					}
					return out, nil
				case "create":
					if err := rejectProjectScopedTemplateMutation(caller); err != nil {
						return nil, err
					}
					if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Compose) == "" {
						return nil, fmt.Errorf("%w: name and compose are required for create", ErrBadInput)
					}
					saved, err := deps.Templates.Save(ctx, templates.Template{
						Name:        strings.TrimSpace(in.Name),
						Description: in.Description,
						Category:    in.Category,
						Origin:      strings.TrimSpace(in.Origin),
						IconURL:     strings.TrimSpace(in.IconURL),
						Compose:     in.Compose,
						Notes:       in.Notes,
						Source:      "custom",
					})
					if err != nil {
						return nil, fmt.Errorf("%w: %w", ErrBadInput, err)
					}
					return saved, nil
				case "update":
					if err := rejectProjectScopedTemplateMutation(caller); err != nil {
						return nil, err
					}
					id := strings.TrimSpace(in.TemplateID)
					if id == "" {
						return nil, fmt.Errorf("%w: templateId is required for update", ErrBadInput)
					}
					existing, err := deps.Templates.Get(ctx, id)
					if errors.Is(err, templates.ErrNotFound) {
						return nil, fmt.Errorf("%w: template not found", ErrBadInput)
					}
					if err != nil {
						return nil, err
					}
					if existing.Source == "builtin" && !isAdminSession(caller) {
						return nil, fmt.Errorf("%w: only session administrators can modify built-in templates", ErrForbidden)
					}
					updated := *existing
					if strings.TrimSpace(in.Name) != "" {
						updated.Name = strings.TrimSpace(in.Name)
					}
					if in.Description != "" {
						updated.Description = in.Description
					}
					if in.Category != "" {
						updated.Category = in.Category
					}
					if in.Origin != "" {
						updated.Origin = strings.TrimSpace(in.Origin)
					}
					if in.IconURL != "" {
						updated.IconURL = strings.TrimSpace(in.IconURL)
					}
					if in.Compose != "" {
						updated.Compose = in.Compose
					}
					if in.Notes != "" {
						updated.Notes = in.Notes
					}
					updated.ID = id
					updated.Source = existing.Source
					saved, err := deps.Templates.Save(ctx, updated)
					if err != nil {
						return nil, fmt.Errorf("%w: %w", ErrBadInput, err)
					}
					return saved, nil
				case "import_url":
					if err := rejectProjectScopedTemplateMutation(caller); err != nil {
						return nil, err
					}
					target := strings.TrimSpace(in.URL)
					if target == "" {
						return nil, fmt.Errorf("%w: url is required for import_url", ErrBadInput)
					}
					res, hostOrigin, err := templates.FetchImportedURLWithStats(ctx, target)
					if err != nil {
						return nil, fmt.Errorf("%w: %w", ErrBadInput, err)
					}
					origin := strings.TrimSpace(in.Origin)
					if origin == "" {
						origin = hostOrigin
					}
					for i := range res.Templates {
						res.Templates[i].Source = "custom"
						res.Templates[i].Origin = origin
					}
					saved, err := deps.Templates.SaveBatch(ctx, res.Templates)
					if err != nil {
						return nil, err
					}
					return map[string]any{
						"count":     len(saved),
						"skipped":   res.Skipped,
						"truncated": res.Truncated,
						"origin":    origin,
					}, nil
				case "delete":
					if err := rejectProjectScopedTemplateMutation(caller); err != nil {
						return nil, err
					}
					if !caller.HasPermission(auth.PermissionDeleteServices) {
						return nil, fmt.Errorf("%w: missing required permission %s", ErrForbidden, auth.PermissionDeleteServices)
					}
					id := strings.TrimSpace(in.TemplateID)
					if id == "" {
						return nil, fmt.Errorf("%w: templateId is required for delete", ErrBadInput)
					}
					existing, err := deps.Templates.Get(ctx, id)
					if errors.Is(err, templates.ErrNotFound) {
						return nil, fmt.Errorf("%w: template not found", ErrBadInput)
					}
					if err != nil {
						return nil, err
					}
					if existing.Source == "builtin" && !isAdminSession(caller) {
						return nil, fmt.Errorf("%w: only session administrators can delete built-in templates", ErrForbidden)
					}
					if err := deps.Templates.Delete(ctx, id); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "id": id}, nil
				case "delete_origin":
					if err := rejectProjectScopedTemplateMutation(caller); err != nil {
						return nil, err
					}
					if !caller.HasPermission(auth.PermissionDeleteServices) {
						return nil, fmt.Errorf("%w: missing required permission %s", ErrForbidden, auth.PermissionDeleteServices)
					}
					origin := strings.TrimSpace(in.Origin)
					if origin == "" {
						return nil, fmt.Errorf("%w: origin is required for delete_origin", ErrBadInput)
					}
					hasBuiltins, err := deps.Templates.OriginHasBuiltins(ctx, origin)
					if err != nil {
						return nil, err
					}
					if hasBuiltins && !isAdminSession(caller) {
						return nil, fmt.Errorf("%w: only session administrators can delete built-in collections", ErrForbidden)
					}
					deleted, err := deps.Templates.DeleteByOrigin(ctx, origin)
					if err != nil {
						return nil, err
					}
					return map[string]any{"deleted": deleted, "origin": origin}, nil
				case "clear_builtins":
					if err := rejectProjectScopedTemplateMutation(caller); err != nil {
						return nil, err
					}
					if !isAdminSession(caller) {
						return nil, fmt.Errorf("%w: only session administrators can clear built-in templates", ErrForbidden)
					}
					deleted, err := deps.Templates.DeleteBySource(ctx, "builtin")
					if err != nil {
						return nil, err
					}
					return map[string]any{"deleted": deleted, "source": "builtin"}, nil
				case "restore_builtins":
					if err := rejectProjectScopedTemplateMutation(caller); err != nil {
						return nil, err
					}
					if !isAdminSession(caller) {
						return nil, fmt.Errorf("%w: only session administrators can restore built-in templates", ErrForbidden)
					}
					restored, err := deps.Templates.RestoreBuiltins(ctx)
					if err != nil {
						return nil, err
					}
					return map[string]any{"restored": restored}, nil
				default:
					return nil, fmt.Errorf("%w: unknown templates_manage action %q", ErrBadInput, in.Action)
				}
			},
		},
	}
}
