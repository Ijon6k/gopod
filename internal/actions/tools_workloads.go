package actions

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/projects"
	"github.com/ijon6k/gopod/internal/services"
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
	actions := make([]Action, 0, 22)
	actions = append(actions, buildWorkloadsProjectsActions(deps)...)
	actions = append(actions, buildWorkloadsServicesActions(deps)...)
	actions = append(actions, buildWorkloadsDeploymentsActions(deps)...)
	actions = append(actions, buildWorkloadsServices2Actions(deps)...)
	actions = append(actions, buildWorkloadsEnvironmentActions(deps)...)
	actions = append(actions, buildWorkloadsQuadletActions(deps)...)
	return actions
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
