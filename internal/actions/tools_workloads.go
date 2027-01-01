package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/projects"
	"github.com/ijon6k/gopod/internal/quadlet"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/workload"
)

// resolveServiceLogContainer resolves the container target for service_logs.
// Multi-container Quadlet/Compose stacks have no container named exactly like
// the service ID, so an omitted containerId must either auto-select the sole
// member or return an actionable error listing available members.
func resolveServiceLogContainer(serviceID, requested string, containers []podman.ContainerItem) (string, []string, error) {
	type member struct {
		name string
		id   string
	}
	var members []member
	for _, ctr := range containers {
		if !containerBelongsToService(serviceID, ctr) {
			continue
		}
		name := ctr.ID
		for _, n := range ctr.Names {
			if clean := strings.TrimPrefix(n, "/"); clean != "" {
				name = clean
				break
			}
		}
		members = append(members, member{name: name, id: ctr.ID})
	}
	sort.Slice(members, func(i, j int) bool { return members[i].name < members[j].name })
	names := make([]string, 0, len(members))
	for _, m := range members {
		names = append(names, m.name)
	}
	req := strings.TrimSpace(requested)
	if req == "" {
		for _, m := range members {
			if m.name == serviceID || m.id == serviceID {
				return m.name, names, nil
			}
		}
		if len(members) == 1 {
			return members[0].name, names, nil
		}
		if len(members) == 0 {
			return serviceID, names, nil
		}
		return "", names, fmt.Errorf("%w: service %s has multiple containers (%s); specify containerId", ErrBadInput, serviceID, strings.Join(names, ", "))
	}
	for _, m := range members {
		if m.name == req || m.id == req || (m.id != "" && strings.HasPrefix(m.id, req)) {
			return m.name, names, nil
		}
	}
	if req != serviceID && !strings.HasPrefix(req, serviceID+"-") && !strings.HasPrefix(req, serviceID+"_") {
		return "", names, fmt.Errorf("%w: container %q does not belong to service %s (available: %s)", ErrForbidden, req, serviceID, strings.Join(names, ", "))
	}
	if len(names) > 0 {
		return "", names, fmt.Errorf("%w: container %q not found for service %s (available: %s)", ErrBadInput, req, serviceID, strings.Join(names, ", "))
	}
	return req, names, nil
}

func buildWorkloadActions(deps Deps) []Action {
	return []Action{
		// ── Projects (5) ───────────────────────────────────────────────────────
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

		// ── Services (6) ───────────────────────────────────────────────────────
		{
			Name:          "services_list",
			Category:      "services",
			Description:   "List services across all accessible projects or filtered by projectId (secrets redacted).",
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
				list, err := deps.Services.ListServices(ctx, pid)
				if err != nil {
					return nil, err
				}
				restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
				out := make([]map[string]any, 0, len(list))
				for _, s := range list {
					if restricted && !allowed[s.ProjectID] {
						continue
					}
					out = append(out, summarizeService(s))
				}
				return map[string]any{"services": out}, nil
			},
		},
		{
			Name:        "services_get",
			Category:    "services",
			Description: "Get a single service configuration and live status (secrets redacted).",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Service ID"),
			}, "serviceId"),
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
				svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil {
					return nil, err
				}
				if svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				out := services.RedactService(*svc)
				if out.HasWebhook && svc.WebhookToken != "" {
					out.WebhookURL = "/api/deploy/webhook/" + svc.WebhookToken
				}
				return out, nil
			},
		},
		{
			Name:        "services_create",
			Category:    "services",
			Description: "Create a new service (application, compose, database, quadlet, or pod) in a project. For private Compose repositories use githubAppId with githubOwner/githubRepo, branch, and composePath.",
			InputSchema: objSchema(map[string]any{
				"projectId":       strProp("Owning project ID"),
				"name":            strProp("Service name"),
				"type":            enumProp("Service type", "application", "compose", "database", "quadlet", "pod"),
				"image":           strProp("Container image (for image-based workloads)"),
				"sourceType":      strProp("Source type: image, git, or compose (GitHub App sources are normalized to git)"),
				"gitRepo":         strProp("Git repository URL (manual Git source)"),
				"gitBranch":       strProp("Git branch (alias for branch)"),
				"branch":          strProp("Git branch"),
				"source":          strProp("Git repository URL (alias for gitRepo)"),
				"githubAppId":     strProp("Configured GitHub App ID for private repository access"),
				"githubOwner":     strProp("GitHub repository owner (e.g. acme)"),
				"githubRepo":      strProp("GitHub repository name (e.g. infra-compose)"),
				"composePath":     strProp("Relative compose file path (default docker-compose.yml)"),
				"composeYaml":     strProp("Inline Compose YAML content"),
				"quadletConfig":   strProp("Inline Quadlet unit INI content"),
				"dockerfilePath":  strProp("Relative Dockerfile path"),
				"gitCredentialId": strProp("Git token credential ID for manual HTTPS private repos"),
				"sshKeyId":        strProp("SSH key credential ID for manual private repos"),
				"buildType":       strProp("Build type (dockerfile, nixpacks, static, etc.)"),
				"buildPath":       strProp("Relative build context path"),
				"publishDir":      strProp("Static publish directory"),
				"installCmd":      strProp("Install command"),
				"buildCmd":        strProp("Build command"),
				"startCmd":        strProp("Start command"),
				"spaOutput":       boolProp("Treat output as SPA"),
				"autoDeploy":      boolProp("Enable auto deploy on webhook"),
				"port":            intProp("Internal container port"),
				"hostPort":        intProp("Optional host port mapping"),
				"runtimeTarget":   strProp("Optional runtime target (standalone, pod, quadlet)"),
				"description":     strProp("Optional description"),
			}, "projectId", "name", "type"),
			Permission:    auth.PermissionCreateServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var svc services.Service
				if err := decodeArgs(raw, &svc); err != nil {
					return nil, err
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				if err := normalizeServiceGitSource(ctx, deps, &svc, nil); err != nil {
					return nil, err
				}
				if caller.User == nil || !caller.User.IsAdmin() || caller.Token != nil {
					svc.RestrictPrivileged = true
				}
				created, err := deps.Services.CreateService(ctx, svc)
				if err != nil {
					return nil, err
				}
				return services.RedactService(*created), nil
			},
		},
		{
			Name:        "services_update",
			Category:    "services",
			Description: "Update mutable fields of an existing service, including switching GitHub App repo/branch/composePath or manual Git credentials (secrets redacted on response).",
			InputSchema: objSchema(map[string]any{
				"serviceId":       strProp("Service ID to update"),
				"name":            strProp("Updated name"),
				"description":     strProp("Updated description"),
				"image":           strProp("Updated container image"),
				"sourceType":      strProp("Updated source type"),
				"source":          strProp("Updated Git repository URL"),
				"gitRepo":         strProp("Updated Git repository URL"),
				"branch":          strProp("Updated Git branch"),
				"gitBranch":       strProp("Updated Git branch"),
				"githubAppId":     strProp("Configured GitHub App ID (empty string clears it)"),
				"githubOwner":     strProp("GitHub repository owner"),
				"githubRepo":      strProp("GitHub repository name"),
				"gitCredentialId": strProp("Git token credential ID (empty string clears it)"),
				"sshKeyId":        strProp("SSH key credential ID (empty string clears it)"),
				"dockerfilePath":  strProp("Updated relative Dockerfile path"),
				"buildType":       strProp("Updated build type"),
				"buildPath":       strProp("Updated relative build context path"),
				"publishDir":      strProp("Updated static publish directory"),
				"installCmd":      strProp("Updated install command"),
				"buildCmd":        strProp("Updated build command"),
				"startCmd":        strProp("Updated start command"),
				"spaOutput":       boolProp("Treat output as SPA"),
				"composePath":     strProp("Updated relative compose path"),
				"composeYaml":     strProp("Updated inline Compose YAML"),
				"quadletConfig":   strProp("Updated inline Quadlet config"),
				"port":            intProp("Updated container port"),
				"hostPort":        intProp("Updated host port"),
				"autoDeploy":      boolProp("Enable or disable auto deploy on webhook"),
				"command":         strProp("Updated command override"),
				"entrypoint":      strProp("Updated entrypoint override"),
			}, "serviceId"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID       string  `json:"serviceId"`
					Name            *string `json:"name"`
					Description     *string `json:"description"`
					Image           *string `json:"image"`
					SourceType      *string `json:"sourceType"`
					Source          *string `json:"source"`
					GitRepo         *string `json:"gitRepo"`
					Branch          *string `json:"branch"`
					GitBranch       *string `json:"gitBranch"`
					GithubAppID     *string `json:"githubAppId"`
					GithubOwner     *string `json:"githubOwner"`
					GithubRepo      *string `json:"githubRepo"`
					GitCredentialID *string `json:"gitCredentialId"`
					SSHKeyID        *string `json:"sshKeyId"`
					DockerfilePath  *string `json:"dockerfilePath"`
					BuildType       *string `json:"buildType"`
					BuildPath       *string `json:"buildPath"`
					PublishDir      *string `json:"publishDir"`
					InstallCmd      *string `json:"installCmd"`
					BuildCmd        *string `json:"buildCmd"`
					StartCmd        *string `json:"startCmd"`
					SPAOutput       *bool   `json:"spaOutput"`
					ComposePath     *string `json:"composePath"`
					ComposeYaml     *string `json:"composeYaml"`
					QuadletConfig   *string `json:"quadletConfig"`
					Port            *int    `json:"port"`
					HostPort        *int    `json:"hostPort"`
					AutoDeploy      *bool   `json:"autoDeploy"`
					Command         *string `json:"command"`
					Entrypoint      *string `json:"entrypoint"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				sid := strings.TrimSpace(in.ServiceID)
				if sid == "" {
					return nil, fmt.Errorf("%w: serviceId is required", ErrBadInput)
				}
				existing, err := deps.Services.GetService(ctx, sid)
				if err != nil || existing == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, existing.ProjectID); err != nil {
					return nil, err
				}
				update := &gitSourceUpdate{}
				if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
					existing.Name = strings.TrimSpace(*in.Name)
				}
				if in.Description != nil {
					existing.Description = *in.Description
				}
				if in.Image != nil {
					existing.Image = *in.Image
				}
				if in.SourceType != nil {
					existing.SourceType = strings.TrimSpace(*in.SourceType)
					update.sourceTypeChanged = true
				}
				if in.Source != nil {
					existing.Source = strings.TrimSpace(*in.Source)
					update.sourceChanged = true
				}
				if in.GitRepo != nil {
					existing.GitRepo = strings.TrimSpace(*in.GitRepo)
					update.gitRepoChanged = true
				}
				if in.Branch != nil {
					existing.Branch = strings.TrimSpace(*in.Branch)
					update.branchChanged = true
				}
				if in.GitBranch != nil {
					existing.GitBranch = strings.TrimSpace(*in.GitBranch)
					update.gitBranchChanged = true
				}
				if in.GithubAppID != nil {
					existing.GithubAppID = strings.TrimSpace(*in.GithubAppID)
					update.appChanged = true
				}
				if in.GithubOwner != nil {
					existing.GithubOwner = strings.TrimSpace(*in.GithubOwner)
					update.ownerChanged = true
				}
				if in.GithubRepo != nil {
					existing.GithubRepo = strings.TrimSpace(*in.GithubRepo)
					update.repoChanged = true
				}
				if in.GitCredentialID != nil {
					existing.GitCredentialID = strings.TrimSpace(*in.GitCredentialID)
				}
				if in.SSHKeyID != nil {
					existing.SSHKeyID = strings.TrimSpace(*in.SSHKeyID)
				}
				if in.DockerfilePath != nil {
					existing.DockerfilePath = strings.TrimSpace(*in.DockerfilePath)
				}
				if in.BuildType != nil {
					existing.BuildType = strings.TrimSpace(*in.BuildType)
				}
				if in.BuildPath != nil {
					existing.BuildPath = strings.TrimSpace(*in.BuildPath)
				}
				if in.PublishDir != nil {
					existing.PublishDir = *in.PublishDir
				}
				if in.InstallCmd != nil {
					existing.InstallCmd = *in.InstallCmd
				}
				if in.BuildCmd != nil {
					existing.BuildCmd = *in.BuildCmd
				}
				if in.StartCmd != nil {
					existing.StartCmd = *in.StartCmd
				}
				if in.SPAOutput != nil {
					existing.SPAOutput = *in.SPAOutput
				}
				if in.ComposePath != nil {
					existing.ComposePath = *in.ComposePath
				}
				if in.ComposeYaml != nil {
					existing.ComposeYaml = *in.ComposeYaml
				}
				if in.QuadletConfig != nil {
					existing.QuadletConfig = *in.QuadletConfig
				}
				if in.Port != nil {
					existing.Port = *in.Port
				}
				if in.HostPort != nil {
					existing.HostPort = *in.HostPort
				}
				if in.AutoDeploy != nil {
					existing.AutoDeploy = *in.AutoDeploy
				}
				if in.Command != nil {
					existing.Command = *in.Command
				}
				if in.Entrypoint != nil {
					existing.Entrypoint = *in.Entrypoint
				}
				if err := normalizeServiceGitSource(ctx, deps, existing, update); err != nil {
					return nil, err
				}
				if err := deps.Services.UpdateService(ctx, *existing); err != nil {
					return nil, err
				}
				updated, _ := deps.Services.GetService(ctx, sid)
				if updated != nil {
					out := services.RedactService(*updated)
					if out.HasWebhook && updated.WebhookToken != "" {
						out.WebhookURL = "/api/deploy/webhook/" + updated.WebhookToken
					}
					return out, nil
				}
				out := services.RedactService(*existing)
				if out.HasWebhook && existing.WebhookToken != "" {
					out.WebhookURL = "/api/deploy/webhook/" + existing.WebhookToken
				}
				return out, nil
			},
		},
		{
			Name:        "services_delete",
			Category:    "services",
			Description: "Delete a service and optionally its persistent volumes.",
			InputSchema: objSchema(map[string]any{
				"serviceId":     strProp("Service ID to delete"),
				"deleteVolumes": boolProp("Also delete associated named volumes"),
			}, "serviceId"),
			Permission:    auth.PermissionDeleteServices,
			RiskLevel:     RiskDestructive,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID     string `json:"serviceId"`
					DeleteVolumes bool   `json:"deleteVolumes"`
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
				if err := deps.Services.DeleteService(ctx, existing.ID, in.DeleteVolumes); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": true, "serviceId": existing.ID}, nil
			},
		},
		{
			Name:        "services_lifecycle",
			Category:    "services",
			Description: "Control a service lifecycle: start, stop, restart, deploy, cancel, or rollback.",
			InputSchema: objSchema(map[string]any{
				"serviceId":    strProp("Service ID"),
				"action":       enumProp("Lifecycle action", "start", "stop", "restart", "deploy", "cancel", "rollback"),
				"deploymentId": strProp("Target deployment ID (for rollback or cancel)"),
				"image":        strProp("Optional image override for rollback"),
				"commit":       strProp("Optional commit override for rollback"),
				"ref":          strProp("Optional git ref/branch/commit for deploy"),
			}, "serviceId", "action"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID    string `json:"serviceId"`
					Action       string `json:"action"`
					DeploymentID string `json:"deploymentId"`
					Image        string `json:"image"`
					Commit       string `json:"commit"`
					Ref          string `json:"ref"`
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
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "start":
					s, err := deps.Services.StartService(ctx, existing.ID)
					if err != nil {
						return nil, err
					}
					return services.RedactService(*s), nil
				case "stop":
					s, err := deps.Services.StopService(ctx, existing.ID)
					if err != nil {
						return nil, err
					}
					return services.RedactService(*s), nil
				case "restart":
					s, err := deps.Services.RestartService(ctx, existing.ID)
					if err != nil {
						return nil, err
					}
					return services.RedactService(*s), nil
				case "deploy":
					var dep *workload.Deployment
					var err error
					if ref := strings.TrimSpace(in.Ref); ref != "" {
						dep, err = deps.Services.StartDeploy(ctx, existing.ID, caller.Source, ref)
					} else {
						dep, err = deps.Services.StartDeploy(ctx, existing.ID, caller.Source)
					}
					if err != nil {
						return nil, err
					}
					dep.ConfigSnapshot = ""
					return dep, nil
				case "cancel":
					if in.DeploymentID != "" {
						dep, err := deps.Services.CancelDeployment(ctx, in.DeploymentID)
						if err != nil {
							return nil, err
						}
						return dep, nil
					}
					s, err := deps.Services.CancelServiceDeployment(ctx, existing.ID)
					if err != nil {
						return nil, err
					}
					return services.RedactService(*s), nil
				case "rollback":
					dep, err := deps.Services.StartDeploy(ctx, existing.ID, "rollback", in.Commit, in.Image, in.DeploymentID)
					if err != nil {
						return nil, err
					}
					dep.ConfigSnapshot = ""
					return dep, nil
				default:
					return nil, fmt.Errorf("%w: unsupported action %q", ErrBadInput, in.Action)
				}
			},
		},

		// ── Deployments & Logs (3) ─────────────────────────────────────────────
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

		// ── Environment & Secrets (3) ──────────────────────────────────────────
		{
			Name:        "env_list",
			Category:    "environment",
			Description: "List environment variable keys for a service. Secret values are masked (write-only by default). Use format=file to retrieve the full .env text with comments and ordering preserved.",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Service ID"),
				"format":    enumProp("Output format", "keyvalue", "file"),
			}, "serviceId"),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string `json:"serviceId"`
					Format    string `json:"format"`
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
				if strings.EqualFold(strings.TrimSpace(in.Format), "file") {
					rawFile := svc.EnvRaw
					if rawFile == "" {
						var b strings.Builder
						for _, ev := range svc.EnvVars {
							b.WriteString(ev.Key + "=" + ev.Value + "\n")
						}
						rawFile = b.String()
					}
					secretKeys := map[string]bool{}
					for _, ev := range svc.EnvVars {
						if ev.Secret {
							secretKeys[ev.Key] = true
						}
					}
					return map[string]any{"serviceId": svc.ID, "format": "file", "content": maskEnvFile(rawFile, secretKeys)}, nil
				}
				redacted := services.RedactEnvVars(svc.EnvVars)
				return map[string]any{"serviceId": svc.ID, "envVars": redacted}, nil
			},
		},
		{
			Name:        "env_set",
			Category:    "environment",
			Description: "Upsert or remove environment variables on a service.",
			InputSchema: objSchema(map[string]any{
				"serviceId":  strProp("Service ID"),
				"rawContent": strProp("Full .env file text preserving comments/order (runtime extracts KEY=VALUE only)"),
				"dryRun":     boolProp("Preview added/changed/removed keys without saving"),
				"upsert": map[string]any{
					"type":        "array",
					"description": "Environment variables to add or update",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"key":    strProp("Variable name"),
							"value":  strProp("Variable value"),
							"secret": boolProp("Mark variable as secret (masked on read)"),
						},
						"required": []string{"key", "value"},
					},
				},
				"remove": map[string]any{
					"type":        "array",
					"description": "Variable keys to remove",
					"items":       map[string]any{"type": "string"},
				},
			}, "serviceId"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID  string            `json:"serviceId"`
					RawContent *string           `json:"rawContent"`
					DryRun     bool              `json:"dryRun"`
					Upsert     []workload.EnvVar `json:"upsert"`
					Remove     []string          `json:"remove"`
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
				oldVars := append([]workload.EnvVar(nil), svc.EnvVars...)
				var merged []workload.EnvVar
				newRaw := svc.EnvRaw
				if in.RawContent != nil {
					parsed, perr := parseEnvFile(*in.RawContent)
					if perr != nil {
						return nil, perr
					}
					merged = mergeEnvVarsWithSecretFlags(parsed, oldVars)
					newRaw = *in.RawContent
				} else {
					removeSet := make(map[string]bool, len(in.Remove))
					for _, k := range in.Remove {
						removeSet[strings.TrimSpace(k)] = true
					}
					idx := make(map[string]int, len(oldVars))
					merged = make([]workload.EnvVar, 0, len(oldVars)+len(in.Upsert))
					for _, ev := range oldVars {
						if removeSet[ev.Key] {
							continue
						}
						idx[ev.Key] = len(merged)
						merged = append(merged, ev)
					}
					for _, ev := range in.Upsert {
						k := strings.TrimSpace(ev.Key)
						if k == "" {
							continue
						}
						ev.Key = k
						if pos, ok := idx[k]; ok {
							merged[pos] = ev
						} else {
							idx[k] = len(merged)
							merged = append(merged, ev)
						}
					}
					if newRaw != "" {
						newRaw = applyItemsToRawEnv(newRaw, in.Upsert, in.Remove)
					}
				}
				diff := diffEnvVars(oldVars, merged)
				if in.DryRun {
					return map[string]any{"serviceId": svc.ID, "dryRun": true, "diff": diff}, nil
				}
				svc.EnvVars = merged
				svc.EnvRaw = newRaw
				if err := deps.Services.UpdateService(ctx, *svc); err != nil {
					return nil, err
				}
				return map[string]any{"serviceId": svc.ID, "envVars": services.RedactEnvVars(svc.EnvVars), "diff": diff}, nil
			},
		},
		{
			Name:        "env_reveal",
			Category:    "environment",
			Description: "Reveal decrypted values for requested secret environment variable keys (requires explicit canRevealSecrets permission).",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Service ID"),
				"keys": map[string]any{
					"type":        "array",
					"description": "Keys to reveal (empty reveals all secret keys)",
					"items":       map[string]any{"type": "string"},
				},
			}, "serviceId"),
			Permission:    auth.PermissionRevealSecrets,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string   `json:"serviceId"`
					Keys      []string `json:"keys"`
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
				keys := in.Keys
				if len(keys) == 0 {
					for _, ev := range svc.EnvVars {
						keys = append(keys, ev.Key)
					}
				}
				vals, err := deps.Services.RevealEnvValues(ctx, svc.ID, keys)
				if err != nil {
					return nil, err
				}
				return map[string]any{"serviceId": svc.ID, "values": vals}, nil
			},
		},

		// ── Quadlet & Pod (3) ──────────────────────────────────────────────────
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

func sortStrings(items []string) {
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j] < items[i] {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
}

func collectSecretValues(ctx context.Context, deps Deps, serviceID string) []string {
	if deps.Services == nil || serviceID == "" {
		return nil
	}
	svc, err := deps.Services.GetService(ctx, serviceID)
	if err != nil || svc == nil {
		return nil
	}
	var secretKeys []string
	for _, ev := range svc.EnvVars {
		if ev.Secret && ev.Key != "" {
			secretKeys = append(secretKeys, ev.Key)
		}
	}
	if len(secretKeys) == 0 {
		return nil
	}
	vals, err := deps.Services.RevealEnvValues(ctx, serviceID, secretKeys)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(vals))
	projLower := strings.ToLower(strings.TrimSpace(svc.ProjectID))
	nameLower := strings.ToLower(strings.TrimSpace(svc.Name))
	idLower := strings.ToLower(strings.TrimSpace(svc.ID))
	for _, v := range vals {
		trimmed := strings.TrimSpace(v)
		// Avoid over-redacting short tokens or values matching project/service identifiers.
		if len(trimmed) < 8 {
			continue
		}
		vl := strings.ToLower(trimmed)
		if vl == projLower || vl == nameLower || vl == idLower {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func summarizeProject(p projects.Project) map[string]any {
	return map[string]any{
		"id":           p.ID,
		"name":         p.Name,
		"description":  p.Description,
		"status":       p.Status,
		"serviceCount": p.ServiceCount,
		"domainCount":  p.DomainCount,
		"cpu":          p.CPU,
		"memory":       p.Memory,
		"createdAt":    formatTimeISO(p.CreatedAt),
	}
}

func summarizeService(s services.Service) map[string]any {
	m := map[string]any{
		"id":            s.ID,
		"projectId":     s.ProjectID,
		"name":          s.Name,
		"type":          s.Type,
		"status":        s.Status,
		"image":         s.Image,
		"port":          s.Port,
		"runtimeTarget": s.RuntimeTarget,
		"inPod":         s.InPod,
		"envCount":      len(s.EnvVars),
		"hasWebhook":    s.HasWebhook,
		"createdAt":     formatTimeISO(s.CreatedAt),
	}
	if s.HostPort > 0 {
		m["hostPort"] = s.HostPort
	}
	if s.PodID != "" {
		m["podId"] = s.PodID
	}
	if s.SourceType != "" {
		m["sourceType"] = s.SourceType
	}
	if s.GitBranch != "" {
		m["gitBranch"] = s.GitBranch
	}
	if s.QuadletUnit != "" {
		m["quadletUnit"] = s.QuadletUnit
		m["quadletActive"] = s.QuadletActive
	}
	return m
}
