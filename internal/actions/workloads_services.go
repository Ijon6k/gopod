package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/workload"
)

func buildWorkloadsServicesActions(deps Deps) []Action {
	return []Action{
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
					if reason := services.UnsafeWorkloadReason(svc, nil); reason != "" {
						return nil, fmt.Errorf("%w: %s", ErrForbidden, reason)
					}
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
				if caller.User == nil || !caller.User.IsAdmin() || caller.Token != nil {
					if reason := services.UnsafeWorkloadReason(*existing, existing); reason != "" {
						return nil, fmt.Errorf("%w: %s", ErrForbidden, reason)
					}
					existing.RestrictPrivileged = true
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
		{
			Name:        "services_clone",
			Category:    "services",
			Description: "Duplicate an existing service into a new stopped service (optionally cross-project, without runtime bindings or domains).",
			InputSchema: objSchema(map[string]any{
				"serviceId":       strProp("Source service ID to clone"),
				"name":            strProp("Optional name for the cloned service (defaults to <name>-copy)"),
				"targetProjectId": strProp("Optional target project ID (defaults to source project)"),
				"copyEnv":         boolProp("Copy environment variables into the clone (default true)"),
			}, "serviceId"),
			Permission:    auth.PermissionCreateServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID       string `json:"serviceId"`
					Name            string `json:"name"`
					TargetProjectID string `json:"targetProjectId"`
					CopyEnv         *bool  `json:"copyEnv"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				src, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil {
					return nil, err
				}
				if src == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, src.ProjectID); err != nil {
					return nil, err
				}
				if deps.Access != nil && caller.User != nil && !caller.User.IsAdmin() {
					allowed, err := deps.Access.CanAccessService(ctx, caller.User.ID, src.ProjectID, src.ID)
					if err != nil || !allowed {
						return nil, fmt.Errorf("%w: access to source service denied", ErrForbidden)
					}
				}
				targetPID := strings.TrimSpace(in.TargetProjectID)
				if targetPID == "" {
					targetPID = src.ProjectID
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, targetPID); err != nil {
					return nil, err
				}
				cloned, err := deps.Services.CloneService(ctx, src.ID, services.CloneServiceInput{
					Name:            in.Name,
					TargetProjectID: targetPID,
					CopyEnv:         in.CopyEnv,
				})
				if err != nil {
					return nil, err
				}
				return services.RedactService(*cloned), nil
			},
		},
	}
}
