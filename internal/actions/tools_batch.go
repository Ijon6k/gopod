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
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/services"
)

func extractExitCodeFromStatus(status string) (int, bool) {
	lower := strings.ToLower(status)
	idx := strings.Index(lower, "exited (")
	if idx < 0 {
		return 0, false
	}
	rest := lower[idx+len("exited ("):]
	end := strings.IndexByte(rest, ')')
	if end <= 0 {
		return 0, false
	}
	var code int
	if _, err := fmt.Sscanf(rest[:end], "%d", &code); err != nil {
		return 0, false
	}
	return code, true
}

func detectOverviewContainerIssue(c podman.ContainerItem) (map[string]any, bool) {
	name := containerDisplayName(c)
	statusLower := strings.ToLower(c.Status)
	stateLower := strings.ToLower(c.State)
	svcID := ""
	if c.Labels != nil {
		svcID = strings.TrimSpace(c.Labels["io.gopod.service"])
	}
	if c.OOMKilled {
		code := c.ExitCode
		if code == 0 {
			code = 137
		}
		return map[string]any{
			"type":        "oom",
			"severity":    "critical",
			"name":        name,
			"serviceId":   svcID,
			"detail":      fmt.Sprintf("Container terminated by OOM killer (exit %d)", code),
			"fingerprint": fmt.Sprintf("oom:%s:%s", firstNonEmpty(svcID, c.ID), firstNonEmpty(c.ExitedAt, c.StartedAt, c.ID)),
		}, true
	}
	if strings.Contains(statusLower, "(unhealthy)") {
		return map[string]any{
			"type":        "unhealthy",
			"severity":    "critical",
			"name":        name,
			"serviceId":   svcID,
			"detail":      "Container health check is failing",
			"fingerprint": fmt.Sprintf("unhealthy:%s:%s", firstNonEmpty(svcID, c.ID), firstNonEmpty(c.StartedAt, c.ID)),
		}, true
	}
	if stateLower == "restarting" || strings.Contains(statusLower, "restarting") {
		return map[string]any{
			"type":        "restarting",
			"severity":    "warning",
			"name":        name,
			"serviceId":   svcID,
			"detail":      "Container is restarting repeatedly",
			"fingerprint": fmt.Sprintf("restarting:%s:%s", firstNonEmpty(svcID, c.ID), firstNonEmpty(c.StartedAt, c.ID)),
		}, true
	}
	isExited := c.Exited || stateLower == "exited" || stateLower == "dead"
	if !isExited {
		return nil, false
	}
	exitCode := c.ExitCode
	hasCode := c.Exited || c.ExitCode != 0
	if parsed, ok := extractExitCodeFromStatus(c.Status); ok {
		exitCode = parsed
		hasCode = true
	}
	if hasCode && exitCode == 0 {
		return nil, false
	}
	if strings.EqualFold(c.RestartPolicy, "no") && (!hasCode || exitCode == 0) {
		return nil, false
	}
	if (hasCode && exitCode != 0) || stateLower == "dead" {
		detail := "Container stopped unexpectedly in dead state"
		if hasCode && exitCode != 0 {
			detail = fmt.Sprintf("Unexpected container exit (code %d)", exitCode)
		}
		return map[string]any{
			"type":        "exited",
			"severity":    "critical",
			"name":        name,
			"serviceId":   svcID,
			"detail":      detail,
			"fingerprint": fmt.Sprintf("exited:%s:%s", firstNonEmpty(svcID, c.ID), firstNonEmpty(c.ExitedAt, fmt.Sprint(exitCode), c.ID)),
		}, true
	}
	return nil, false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func resolveBatchServices(ctx context.Context, caller Caller, deps Deps, serviceIDs []string, projectID string, maxCount int) ([]services.Service, error) {
	if deps.Services == nil {
		return nil, errors.New("services service unavailable")
	}
	seen := map[string]bool{}
	var out []services.Service
	pid := strings.TrimSpace(projectID)
	if len(serviceIDs) > 0 {
		if len(serviceIDs) > maxCount {
			return nil, fmt.Errorf("%w: too many serviceIds (max %d)", ErrBadInput, maxCount)
		}
		for _, rawID := range serviceIDs {
			id := strings.TrimSpace(rawID)
			if id == "" || seen[id] {
				continue
			}
			svc, err := deps.Services.GetService(ctx, id)
			if err != nil || svc == nil {
				return nil, fmt.Errorf("%w: service %q not found", ErrBadInput, id)
			}
			if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
				return nil, err
			}
			seen[id] = true
			out = append(out, *svc)
		}
		return out, nil
	}
	if pid == "" {
		return nil, fmt.Errorf("%w: specify either serviceIds or projectId", ErrBadInput)
	}
	if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
		return nil, err
	}
	list, err := deps.Services.ListServices(ctx, pid)
	if err != nil {
		return nil, err
	}
	if len(list) > maxCount {
		list = list[:maxCount]
	}
	return list, nil
}

func buildBatchActions(deps Deps) []Action {
	return []Action{
		{
			Name:          "cluster_overview",
			Category:      "monitoring",
			Description:   "Single-call compact operational snapshot: host vitals, project/service counts, dynamic active incidents (ignoring clean exitCode=0 and one-shot containers), and latest 5 deployments.",
			InputSchema:   objSchema(map[string]any{}),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, _ json.RawMessage) (any, error) {
				restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
				out := map[string]any{}

				if !restricted && deps.Runtime != nil {
					if info, err := deps.Runtime.GetSystemInfo(ctx); err == nil && info != nil {
						out["host"] = map[string]any{
							"hostname":      info.Hostname,
							"cpuUsage":      info.CPUUsage,
							"memoryUsedGB":  info.MemUsedGB,
							"memoryTotalGB": info.MemTotalGB,
							"diskUsedGB":    info.StorageUsedGB,
							"diskTotalGB":   info.StorageTotalGB,
							"uptime":        info.Uptime,
							"runningCount":  info.RunningCount,
							"totalCount":    info.TotalCount,
							"podmanVersion": info.PodmanVersion,
						}
					}
				}

				counts := map[string]int{}
				issues := []map[string]any{}
				type depEntry struct {
					svcName string
					dep     services.Deployment
					at      time.Time
				}
				var allDeps []depEntry

				if deps.Projects != nil {
					if projs, err := deps.Projects.ListProjects(ctx); err == nil {
						n := 0
						for _, p := range projs {
							if restricted && !allowed[p.ID] {
								continue
							}
							n++
						}
						counts["projects"] = n
					}
				}

				svcProject := map[string]string{}
				if deps.Services != nil {
					if svcs, err := deps.Services.ListServices(ctx, ""); err == nil {
						for _, s := range svcs {
							if restricted && !allowed[s.ProjectID] {
								continue
							}
							svcProject[s.ID] = s.ProjectID
							counts["services"]++
							switch strings.ToLower(s.Status) {
							case "running", "healthy":
								counts["running"]++
							case "degraded":
								counts["degraded"]++
							case "failed", "unhealthy":
								counts["failed"]++
							default:
								counts["stopped"]++
							}
							if dlist, derr := deps.Services.ListDeployments(ctx, s.ID); derr == nil && len(dlist) > 0 {
								latest := dlist[0]
								at := latest.StartedAt
								if latest.FinishedAt != nil && !latest.FinishedAt.IsZero() {
									at = *latest.FinishedAt
								}
								allDeps = append(allDeps, depEntry{svcName: s.Name, dep: latest, at: at})
								if strings.EqualFold(latest.Status, "failed") {
									issues = append(issues, map[string]any{
										"type":        "deployment",
										"severity":    "critical",
										"name":        s.Name,
										"serviceId":   s.ID,
										"detail":      firstNonEmpty(latest.CommitMessage, "Latest deployment failed"),
										"fingerprint": fmt.Sprintf("deployment:%s:%s", s.ID, latest.ID),
									})
								}
							}
						}
					}
				}

				if deps.Runtime != nil {
					if ctrs, err := deps.Runtime.GetContainers(ctx); err == nil {
						for _, c := range ctrs {
							if restricted {
								pid := ""
								if c.Labels != nil {
									pid = strings.TrimSpace(c.Labels["io.gopod.project"])
								}
								if pid == "" && c.Labels != nil {
									pid = svcProject[strings.TrimSpace(c.Labels["io.gopod.service"])]
								}
								if pid == "" || !allowed[pid] {
									continue
								}
							}
							if issue, ok := detectOverviewContainerIssue(c); ok {
								issues = append(issues, issue)
							}
						}
					}
				}

				sort.Slice(allDeps, func(i, j int) bool { return allDeps[i].at.After(allDeps[j].at) })
				recent := make([]map[string]any, 0, 5)
				for i := 0; i < len(allDeps) && i < 5; i++ {
					d := allDeps[i].dep
					ver := d.Version
					if ver == "" && d.Number > 0 {
						ver = fmt.Sprintf("#%d", d.Number)
					}
					recent = append(recent, map[string]any{
						"id":          d.ID,
						"serviceId":   d.ServiceID,
						"serviceName": allDeps[i].svcName,
						"status":      d.Status,
						"version":     ver,
						"startedAt":   d.StartedAt,
					})
				}

				out["counts"] = counts
				out["issues"] = issues
				out["recentDeployments"] = recent
				return out, nil
			},
		},
		{
			Name:        "batch_service_inspect",
			Category:    "services",
			Description: "Inspect up to 10 services (or all services in a project) in one call with selectable sections: status, deployments, domains, logs, env (secrets always masked).",
			InputSchema: objSchema(map[string]any{
				"serviceIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Up to 10 service IDs"},
				"projectId":  strProp("Alternative: inspect services in this project"),
				"include":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Sections to include: status, deployments, domains, logs, env"},
				"tail":       intProp("Log tail lines when include contains logs (default 30, max 100)"),
			}),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceIDs []string `json:"serviceIds"`
					ProjectID  string   `json:"projectId"`
					Include    []string `json:"include"`
					Tail       int      `json:"tail"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				svcs, err := resolveBatchServices(ctx, caller, deps, in.ServiceIDs, in.ProjectID, 10)
				if err != nil {
					return nil, err
				}
				want := map[string]bool{}
				if len(in.Include) == 0 {
					want["status"] = true
					want["deployments"] = true
					want["domains"] = true
				} else {
					for _, s := range in.Include {
						want[strings.ToLower(strings.TrimSpace(s))] = true
					}
				}
				tail := in.Tail
				if tail <= 0 {
					tail = 30
				}
				if tail > 100 {
					tail = 100
				}
				var ctrs []podman.ContainerItem
				if want["logs"] && deps.Runtime != nil {
					ctrs, _ = deps.Runtime.GetContainers(ctx)
				}

				results := make([]map[string]any, 0, len(svcs))
				for _, svc := range svcs {
					entry := map[string]any{
						"serviceId": svc.ID,
						"name":      svc.Name,
						"projectId": svc.ProjectID,
					}
					if want["status"] {
						entry["status"] = svc.Status
						entry["type"] = svc.Type
						entry["runtimeTarget"] = svc.RuntimeTarget
					}
					if want["deployments"] {
						if dl, derr := deps.Services.ListDeployments(ctx, svc.ID); derr == nil && len(dl) > 0 {
							latest := dl[0]
							entry["latestDeployment"] = map[string]any{
								"id":        latest.ID,
								"status":    latest.Status,
								"version":   latest.Version,
								"startedAt": latest.StartedAt,
							}
						}
					}
					if want["domains"] && deps.Ingress != nil {
						if dl, derr := deps.Ingress.ListDomains(ctx, svc.ProjectID); derr == nil {
							doms := []map[string]any{}
							for _, d := range dl {
								if d.ServiceID == svc.ID {
									doms = append(doms, map[string]any{"hostname": d.Hostname, "tls": d.TLS, "dnsStatus": d.DNSStatus})
								}
							}
							entry["domains"] = doms
						}
					}
					if want["env"] {
						red := services.RedactService(svc)
						entry["envVars"] = red.EnvVars
					}
					if want["logs"] && deps.Runtime != nil {
						secrets := collectSecretValues(ctx, deps, svc.ID)
						target, _, terr := resolveServiceLogContainer(svc.ID, "", ctrs)
						if terr == nil && target != "" {
							if logText, lerr := deps.Runtime.GetContainerLogsWithOptions(ctx, target, tail, true); lerr == nil {
								entry["recentLogs"] = RedactText(logText, secrets)
							}
						} else if svc.RuntimeTarget == "quadlet" {
							if jText, jerr := deps.Services.GetServiceJournal(ctx, svc.ID, tail); jerr == nil {
								entry["recentLogs"] = RedactText(jText, secrets)
							}
						}
					}
					results = append(results, entry)
				}
				return map[string]any{"count": len(results), "results": results}, nil
			},
		},
		{
			Name:        "batch_service_lifecycle",
			Category:    "services",
			Description: "Run start, stop, restart, or deploy across up to 20 services (or all services in a project). All targets are authorized before mutation. Supports dryRun=true.",
			InputSchema: objSchema(map[string]any{
				"action":     enumProp("Lifecycle action", "start", "stop", "restart", "deploy"),
				"serviceIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Up to 20 service IDs"},
				"projectId":  strProp("Alternative: target all services in this project"),
				"dryRun":     boolProp("Preview affected services without executing changes"),
			}, "action"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action     string   `json:"action"`
					ServiceIDs []string `json:"serviceIds"`
					ProjectID  string   `json:"projectId"`
					DryRun     bool     `json:"dryRun"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				act := strings.ToLower(strings.TrimSpace(in.Action))
				switch act {
				case "start", "stop", "restart", "deploy":
				default:
					return nil, fmt.Errorf("%w: action must be start, stop, restart, or deploy", ErrBadInput)
				}
				svcs, err := resolveBatchServices(ctx, caller, deps, in.ServiceIDs, in.ProjectID, 20)
				if err != nil {
					return nil, err
				}
				if in.DryRun {
					targets := make([]map[string]any, 0, len(svcs))
					for _, s := range svcs {
						targets = append(targets, map[string]any{
							"serviceId":     s.ID,
							"name":          s.Name,
							"projectId":     s.ProjectID,
							"currentStatus": s.Status,
						})
					}
					return map[string]any{"dryRun": true, "action": act, "targets": targets}, nil
				}

				results := make([]map[string]any, 0, len(svcs))
				succeeded := 0
				failed := 0
				for _, s := range svcs {
					var opErr error
					row := map[string]any{"serviceId": s.ID, "name": s.Name}
					switch act {
					case "start":
						_, opErr = deps.Services.StartService(ctx, s.ID)
					case "stop":
						_, opErr = deps.Services.StopService(ctx, s.ID)
					case "restart":
						_, opErr = deps.Services.RestartService(ctx, s.ID)
					case "deploy":
						dep, derr := deps.Services.StartDeploy(ctx, s.ID, caller.Source)
						opErr = derr
						if dep != nil {
							row["deploymentId"] = dep.ID
						}
					}
					if opErr != nil {
						failed++
						row["ok"] = false
						row["error"] = opErr.Error()
					} else {
						succeeded++
						row["ok"] = true
					}
					results = append(results, row)
				}
				return map[string]any{
					"action":    act,
					"succeeded": succeeded,
					"failed":    failed,
					"results":   results,
				}, nil
			},
		},
	}
}
