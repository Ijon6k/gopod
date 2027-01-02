package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/notifications"
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/runtime"
)

var controlPlaneContainers = map[string]bool{
	"gopod":        true,
	"gopod-caddy":  true,
	"gopod-infra":  true,
	"gopod-server": true,
}

// validateContainerExecTarget enforces the container_exec security boundary.
// It is separated for focused unit tests.
func validateContainerExecTarget(name string, labels map[string]string) error {
	clean := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "/")))
	if clean == "" {
		return fmt.Errorf("%w: container target is required", ErrBadInput)
	}
	if controlPlaneContainers[clean] {
		return fmt.Errorf("%w: container %q is part of the GOPOD control plane and cannot be exec-targeted", ErrForbidden, name)
	}
	if labels == nil || (strings.TrimSpace(labels["io.gopod.service"]) == "" &&
		strings.TrimSpace(labels["io.gopod.project"]) == "" &&
		strings.TrimSpace(labels["com.docker.compose.project"]) == "" &&
		strings.TrimSpace(labels["io.podman.compose.project"]) == "") {
		return fmt.Errorf("%w: container %q is not labeled as a GOPOD-managed workload", ErrForbidden, name)
	}
	return nil
}

func validateExecArgv(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("%w: argv must contain the executable and arguments", ErrBadInput)
	}
	if len(argv) > 64 {
		return fmt.Errorf("%w: argv exceeds maximum of 64 entries", ErrBadInput)
	}
	if strings.TrimSpace(argv[0]) == "" {
		return fmt.Errorf("%w: argv[0] must not be empty", ErrBadInput)
	}
	total := 0
	for _, a := range argv {
		if strings.ContainsRune(a, 0) {
			return fmt.Errorf("%w: argv must not contain NUL bytes", ErrBadInput)
		}
		total += len(a)
	}
	if total > 16*1024 {
		return fmt.Errorf("%w: argv is too large", ErrBadInput)
	}
	return nil
}

func buildOpsActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "container_exec",
			Category:    "runtime",
			Description: "Execute a non-interactive command inside a GOPOD-managed user workload container using an argv array (never a shell string). Requires explicit canExecContainers permission (off by default).",
			InputSchema: objSchema(map[string]any{
				"serviceId":      strProp("Owning service ID (used for project scope enforcement)"),
				"containerId":    strProp("Container name or ID (optional when the service has exactly one container)"),
				"argv":           map[string]any{"type": "array", "description": "Command and arguments passed directly to podman exec (no shell)", "items": map[string]any{"type": "string"}, "minItems": 1},
				"timeoutSeconds": intProp("Execution timeout in seconds (clamped to 15-30, default 20)"),
			}, "argv"),
			Permission:    auth.PermissionExecContainers,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID      string   `json:"serviceId"`
					ContainerID    string   `json:"containerId"`
					Argv           []string `json:"argv"`
					TimeoutSeconds int      `json:"timeoutSeconds"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if err := validateExecArgv(in.Argv); err != nil {
					return nil, err
				}
				if deps.Runtime == nil {
					return nil, errors.New("runtime service unavailable")
				}
				serviceID := strings.TrimSpace(in.ServiceID)
				if serviceID == "" {
					return nil, fmt.Errorf("%w: serviceId is required", ErrBadInput)
				}
				svc, err := deps.Services.GetService(ctx, serviceID)
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				containers, err := deps.Runtime.GetContainers(ctx)
				if err != nil {
					return nil, err
				}
				targetName, targetID, err := resolveExecContainer(svc.ID, in.ContainerID, containers)
				if err != nil {
					return nil, err
				}
				target := targetName
				if target == "" {
					target = targetID
				}
				timeout := in.TimeoutSeconds
				if timeout <= 0 {
					timeout = 20
				}
				if timeout < 15 {
					timeout = 15
				}
				if timeout > 30 {
					timeout = 30
				}
				res, err := deps.Runtime.ExecContainer(ctx, target, in.Argv, time.Duration(timeout)*time.Second, 24*1024)
				secrets := collectSecretValues(ctx, deps, svc.ID)
				redactedCmd := RedactText(strings.Join(in.Argv, " "), secrets)
				if err != nil {
					if deps.Audit != nil {
						_ = deps.Audit.Record(ctx, "container_exec", caller.ActorLabel(), execAuditTarget(target, -1, redactedCmd), "runtime", caller.IP, "failure")
					}
					return nil, err
				}
				payload, redactedRes := formatExecResult(svc.ID, target, res, redactedCmd, secrets)
				if deps.Audit != nil {
					status := "success"
					if res.ExitCode != 0 {
						status = "failure"
					}
					_ = deps.Audit.Record(ctx, "container_exec", caller.ActorLabel(), execAuditTarget(target, res.ExitCode, redactedCmd), "runtime", caller.IP, status)
				}
				_ = redactedRes
				return payload, nil
			},
		},
		{
			Name:          "service_diagnose",
			Category:      "services",
			Description:   "Read-only single-call diagnosis for a service: status, latest deployment error, brief logs, domain/DNS status, and gopod-net connectivity.",
			InputSchema:   objSchema(map[string]any{"serviceId": strProp("Service ID to diagnose")}, "serviceId"),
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
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				secrets := collectSecretValues(ctx, deps, svc.ID)
				out := map[string]any{
					"serviceId": svc.ID,
					"name":      svc.Name,
					"status":    svc.Status,
					"type":      svc.Type,
				}
				depsList, _ := deps.Services.ListDeployments(ctx, svc.ID)
				if len(depsList) > 0 {
					latest := depsList[0]
					depInfo := map[string]any{
						"id":            latest.ID,
						"status":        latest.Status,
						"commitHash":    latest.CommitHash,
						"commitMessage": latest.CommitMessage,
						"finishedAt":    latest.FinishedAt,
					}
					if logs, lerr := deps.Services.GetDeploymentLogs(ctx, latest.ID); lerr == nil && strings.TrimSpace(logs) != "" {
						lines := lastNLogLines(logs, 40)
						depInfo["logTail"] = RedactText(lines, secrets)
					}
					out["latestDeployment"] = depInfo
					if latest.Status == "failed" {
						if logs, lerr := deps.Services.GetDeploymentLogs(ctx, latest.ID); lerr == nil {
							out["latestError"] = RedactText(extractLastErrorLine(logs), secrets)
						}
					}
				}
				if deps.Runtime != nil {
					containers, cerr := deps.Runtime.GetContainers(ctx)
					memberNames := map[string]bool{}
					if cerr == nil {
						members := make([]map[string]any, 0)
						for _, c := range containers {
							if !containerBelongsToService(svc.ID, c) {
								continue
							}
							name := containerDisplayName(c)
							memberNames[name] = true
							entry := map[string]any{"name": name, "id": c.ID, "status": c.Status, "state": c.State}
							if logs, lerr := deps.Runtime.GetContainerLogsWithOptions(ctx, c.ID, 30, false); lerr == nil {
								entry["logTail"] = RedactText(lastNLogLines(logs, 30), secrets)
							}
							members = append(members, entry)
						}
						out["containers"] = members
					}
					if nets, nerr := deps.Runtime.GetNetworksInventory(ctx); nerr == nil {
						connected := false
						attached := []string{}
						for _, n := range nets {
							if n.Name == "gopod-net" {
								out["gopodNetExists"] = true
								attached = n.Containers
								for _, c := range n.Containers {
									if memberNames[c] {
										connected = true
									}
								}
							}
						}
						out["gopodNet"] = map[string]any{"exists": out["gopodNetExists"] == true, "serviceConnected": connected, "attachedContainers": attached}
					}
				}
				if deps.Ingress != nil {
					if domains, derr := deps.Ingress.ListDomains(ctx, svc.ProjectID); derr == nil {
						mine := make([]map[string]any, 0)
						for _, d := range domains {
							if d.ServiceID == svc.ID {
								mine = append(mine, map[string]any{"hostname": d.Hostname, "targetContainer": d.TargetContainer, "containerPort": d.ContainerPort, "dnsStatus": d.DNSStatus, "resolvedIp": d.ResolvedIP, "dnsCheck": d.DNSCheck})
							}
						}
						out["domains"] = mine
					}
				}
				return out, nil
			},
		},
		{
			Name:        "notifications_manage",
			Category:    "notifications",
			Description: "Manage Discord, Telegram, SMTP email, or generic webhook notification channels.",
			InputSchema: objSchema(map[string]any{
				"action":        enumProp("Notification action", "list", "create", "delete", "test"),
				"channelId":     strProp("Channel ID (required for delete, test)"),
				"name":          strProp("Channel display name (required for create)"),
				"provider":      enumProp("Provider type (required for create)", "discord", "telegram", "smtp", "webhook"),
				"webhookUrl":    strProp("Webhook URL for discord or webhook providers"),
				"signingSecret": strProp("Optional HMAC-SHA256 secret for webhook provider"),
				"botToken":      strProp("Bot token for telegram provider"),
				"chatId":        strProp("Chat ID for telegram provider"),
				"smtpHost":      strProp("SMTP server host"),
				"smtpPort":      intProp("SMTP server port (default 587)"),
				"smtpUser":      strProp("SMTP username"),
				"smtpPass":      strProp("SMTP password"),
				"smtpFrom":      strProp("SMTP sender email"),
				"smtpTo":        strProp("Comma-separated recipient emails"),
				"smtpTls":       enumProp("SMTP TLS mode", "starttls", "tls", "none"),
				"events":        map[string]any{"type": "array", "description": "Subscribed event keys", "items": strProp("Event key")},
				"projectId":     strProp("Optional project scope ID"),
				"serviceId":     strProp("Optional service scope ID"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: false,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.User == nil || !caller.User.IsAdmin() || caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: administrator privileges required to manage notifications", ErrForbidden)
				}
				var in struct {
					Action        string   `json:"action"`
					ChannelID     string   `json:"channelId"`
					Name          string   `json:"name"`
					Provider      string   `json:"provider"`
					WebhookURL    string   `json:"webhookUrl"`
					SigningSecret string   `json:"signingSecret"`
					BotToken      string   `json:"botToken"`
					ChatID        string   `json:"chatId"`
					SMTPHost      string   `json:"smtpHost"`
					SMTPPort      int      `json:"smtpPort"`
					SMTPUser      string   `json:"smtpUser"`
					SMTPPass      string   `json:"smtpPass"`
					SMTPFrom      string   `json:"smtpFrom"`
					SMTPTo        string   `json:"smtpTo"`
					SMTPTLS       string   `json:"smtpTls"`
					Events        []string `json:"events"`
					ProjectID     *string  `json:"projectId"`
					ServiceID     *string  `json:"serviceId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if deps.Notifications == nil {
					return nil, errors.New("notifications service unavailable")
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					channels, err := deps.Notifications.ListChannels(ctx)
					if err != nil {
						return nil, err
					}
					return map[string]any{"channels": channels}, nil
				case "create":
					ch, err := deps.Notifications.CreateChannel(ctx, notifications.UpsertChannelRequest{
						Name:          in.Name,
						Provider:      in.Provider,
						WebhookURL:    in.WebhookURL,
						SigningSecret: in.SigningSecret,
						BotToken:      in.BotToken,
						ChatID:        in.ChatID,
						SMTPHost:      in.SMTPHost,
						SMTPPort:      in.SMTPPort,
						SMTPUser:      in.SMTPUser,
						SMTPPass:      in.SMTPPass,
						SMTPFrom:      in.SMTPFrom,
						SMTPTo:        in.SMTPTo,
						SMTPTLS:       in.SMTPTLS,
						Events:        in.Events,
						ProjectID:     in.ProjectID,
						ServiceID:     in.ServiceID,
					})
					if err != nil {
						return nil, fmt.Errorf("%w: %v", ErrBadInput, err)
					}
					return ch, nil
				case "delete":
					id := strings.TrimSpace(in.ChannelID)
					if id == "" {
						return nil, fmt.Errorf("%w: channelId is required for delete", ErrBadInput)
					}
					if err := deps.Notifications.DeleteChannel(ctx, id); err != nil {
						return nil, err
					}
					return map[string]any{"channelId": id, "deleted": true}, nil
				case "test":
					id := strings.TrimSpace(in.ChannelID)
					if id == "" {
						return nil, fmt.Errorf("%w: channelId is required for test", ErrBadInput)
					}
					if err := deps.Notifications.TestChannel(ctx, id); err != nil {
						return nil, err
					}
					return map[string]any{"channelId": id, "sent": true}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, delete, or test", ErrBadInput)
				}
			},
		},
		{
			Name:        "auth_mfa_manage",
			Category:    "auth",
			Description: "Inspect TOTP MFA status for a user or perform an administrator MFA reset (never leaks secrets or recovery codes).",
			InputSchema: objSchema(map[string]any{
				"action": enumProp("MFA action", "status", "admin_disable"),
				"userId": strProp("Optional target user ID (defaults to caller for status; required for admin_disable)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: false,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.User == nil || caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot manage MFA", ErrForbidden)
				}
				var in struct {
					Action string `json:"action"`
					UserID string `json:"userId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if deps.Auth == nil {
					return nil, errors.New("auth service unavailable")
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "status":
					targetID := strings.TrimSpace(in.UserID)
					if targetID == "" {
						targetID = caller.User.ID
					} else if targetID != caller.User.ID && !caller.User.IsAdmin() {
						return nil, fmt.Errorf("%w: administrator privileges required to inspect another user's MFA status", ErrForbidden)
					}
					enabled, err := deps.Auth.GetMFAStatus(ctx, targetID)
					if err != nil {
						return nil, err
					}
					return map[string]any{"userId": targetID, "totpEnabled": enabled}, nil
				case "admin_disable":
					if !caller.User.IsAdmin() {
						return nil, fmt.Errorf("%w: administrator privileges required to reset MFA", ErrForbidden)
					}
					targetID := strings.TrimSpace(in.UserID)
					if targetID == "" {
						return nil, fmt.Errorf("%w: userId is required for admin_disable", ErrBadInput)
					}
					if err := deps.Auth.AdminDisableMFA(ctx, caller.User.Email, targetID, caller.IP); err != nil {
						return nil, err
					}
					return map[string]any{"userId": targetID, "totpEnabled": false}, nil
				default:
					return nil, fmt.Errorf("%w: action must be status or admin_disable", ErrBadInput)
				}
			},
		},
		{
			Name:        "auth_invitations_manage",
			Category:    "auth",
			Description: "List, create, or revoke single-use user invitation links (admin-only; creating an admin invite requires a session administrator).",
			InputSchema: objSchema(map[string]any{
				"action":         enumProp("Invitation action", "list", "create", "revoke"),
				"email":          strProp("Invitee email address (for create)"),
				"role":           enumProp("Role assigned on acceptance", "member", "admin"),
				"id":             strProp("Invitation ID (for revoke)"),
				"expiresInHours": intProp("Link validity in hours (1-168, default 72)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: false,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.User == nil || !caller.User.IsAdmin() || caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: administrator privileges required to manage invitations", ErrForbidden)
				}
				if deps.Access == nil {
					return nil, errors.New("access checker unavailable")
				}
				var in struct {
					Action         string `json:"action"`
					Email          string `json:"email"`
					Role           string `json:"role"`
					ID             string `json:"id"`
					ExpiresInHours int    `json:"expiresInHours"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					items, err := deps.Access.ListInvitations(ctx)
					if err != nil {
						return nil, err
					}
					return map[string]any{"invitations": items}, nil
				case "create":
					role := strings.ToLower(strings.TrimSpace(in.Role))
					if role == "admin" && !isAdminSession(caller) {
						return nil, fmt.Errorf("%w: only session administrators can create admin invitations", ErrForbidden)
					}
					if role == "" {
						role = "member"
					}
					resp, err := deps.Access.CreateInvitation(ctx, auth.CreateInvitationRequest{
						Email:          in.Email,
						Role:           role,
						ExpiresInHours: in.ExpiresInHours,
					}, caller.User.Email)
					if err != nil {
						return nil, fmt.Errorf("%w: %w", ErrBadInput, err)
					}
					return resp, nil
				case "revoke":
					id := strings.TrimSpace(in.ID)
					if id == "" {
						return nil, fmt.Errorf("%w: id is required for revoke", ErrBadInput)
					}
					deleted, err := deps.Access.RevokeInvitation(ctx, id)
					if err != nil {
						return nil, err
					}
					if !deleted {
						return nil, fmt.Errorf("%w: invitation not found", ErrBadInput)
					}
					return map[string]any{"deleted": true, "id": id}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, or revoke", ErrBadInput)
				}
			},
		},
	}
}

// formatExecResult redacts secrets from command output and returns the public
// action payload plus the redacted runtime result for assertions.
func formatExecResult(serviceID, container string, res runtime.ExecResult, redactedCmd string, secrets []string) (map[string]any, runtime.ExecResult) {
	res.Stdout = RedactText(res.Stdout, secrets)
	res.Stderr = RedactText(res.Stderr, secrets)
	payload := map[string]any{
		"serviceId":   serviceID,
		"container":   container,
		"exitCode":    res.ExitCode,
		"stdout":      res.Stdout,
		"stderr":      res.Stderr,
		"truncated":   res.Truncated,
		"timedOut":    res.TimedOut,
		"durationMs":  res.DurationMs,
		"commandLine": redactedCmd,
	}
	return payload, res
}

func execAuditTarget(container string, exitCode int, redactedCmd string) string {
	target := fmt.Sprintf("container=%s exitCode=%d command=%s", container, exitCode, redactedCmd)
	if len(target) > 500 {
		target = target[:500] + "..."
	}
	return target
}

func resolveExecContainer(serviceID, requested string, containers []podman.ContainerItem) (string, string, error) {
	req := strings.TrimSpace(requested)
	var candidates []podman.ContainerItem
	for _, c := range containers {
		if containerBelongsToService(serviceID, c) {
			candidates = append(candidates, c)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return containerDisplayName(candidates[i]) < containerDisplayName(candidates[j]) })
	pick := func(c podman.ContainerItem) (string, string, error) {
		name := containerDisplayName(c)
		if err := validateContainerExecTarget(name, c.Labels); err != nil {
			return "", "", err
		}
		if !containerBelongsToService(serviceID, c) {
			return "", "", fmt.Errorf("%w: container %q does not belong to service %s", ErrForbidden, name, serviceID)
		}
		return name, c.ID, nil
	}
	if req != "" {
		for _, c := range candidates {
			if containerDisplayName(c) == req || c.ID == req || (len(c.ID) >= 12 && strings.HasPrefix(c.ID, req)) {
				return pick(c)
			}
		}
		// Still check for control-plane / cross-service targets to return a precise error.
		for _, c := range containers {
			name := containerDisplayName(c)
			if name == req || c.ID == req {
				if err := validateContainerExecTarget(name, c.Labels); err != nil {
					return "", "", err
				}
				return "", "", fmt.Errorf("%w: container %q does not belong to service %s", ErrForbidden, name, serviceID)
			}
		}
		return "", "", fmt.Errorf("%w: container %q not found for service %s", ErrBadInput, req, serviceID)
	}
	if len(candidates) == 0 {
		return "", "", fmt.Errorf("%w: no container found for service %s", ErrBadInput, serviceID)
	}
	if len(candidates) > 1 {
		names := make([]string, 0, len(candidates))
		for _, c := range candidates {
			names = append(names, containerDisplayName(c))
		}
		return "", "", fmt.Errorf("%w: service %s has multiple containers (%s); specify containerId", ErrBadInput, serviceID, strings.Join(names, ", "))
	}
	return pick(candidates[0])
}

func containerDisplayName(c podman.ContainerItem) string {
	name := c.ID
	for _, n := range c.Names {
		if clean := strings.TrimPrefix(n, "/"); clean != "" {
			name = clean
			break
		}
	}
	return name
}

func lastNLogLines(text string, n int) string {
	if n <= 0 {
		return ""
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func extractLastErrorLine(logs string) string {
	lines := strings.Split(logs, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "denied") {
			return line
		}
	}
	return "deployment failed"
}
