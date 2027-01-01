package deployer

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/ijon6k/gopod/internal/compose"
	"github.com/ijon6k/gopod/internal/podman"
)

const composeIngressNetwork = "gopod-net"

func composeServiceNameFromContainer(c podman.ContainerItem, projectName string) string {
	if c.Labels != nil {
		if svc := strings.TrimSpace(c.Labels["com.docker.compose.service"]); svc != "" {
			return svc
		}
		if svc := strings.TrimSpace(c.Labels["io.podman.compose.service"]); svc != "" {
			return svc
		}
	}
	if len(c.Names) == 0 {
		return ""
	}
	name := strings.TrimPrefix(strings.TrimSpace(c.Names[0]), "/")
	if projectName != "" {
		for _, sep := range []string{"_", "-"} {
			if strings.HasPrefix(name, projectName+sep) {
				name = strings.TrimPrefix(name, projectName+sep)
				break
			}
		}
	}
	if i := strings.LastIndex(name, "_"); i > 0 {
		if suffix := name[i+1:]; suffix != "" && allDigits(suffix) {
			name = name[:i]
		}
	} else if i := strings.LastIndex(name, "-"); i > 0 {
		if suffix := name[i+1:]; suffix != "" && allDigits(suffix) {
			name = name[:i]
		}
	}
	return name
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// composeMemberAliases computes the deterministic canonical aliases a Compose
// container must expose on gopod-net. It covers both the Compose service key
// and an explicit container_name because the UI stores either value as a
// domain's targetContainer.
func composeMemberAliases(serviceID, projectName string, c podman.ContainerItem, services []compose.ExtractedCompose) []string {
	serviceName := composeServiceNameFromContainer(c, projectName)
	candidates := make([]string, 0, 3)
	if serviceName != "" {
		candidates = append(candidates, serviceName)
	}
	for _, svc := range services {
		if serviceName != "" && svc.ServiceName != serviceName {
			continue
		}
		if svc.ContainerName != "" && svc.ContainerName != serviceName {
			candidates = append(candidates, svc.ContainerName)
		}
	}
	if len(candidates) == 0 && len(c.Names) > 0 {
		candidates = append(candidates, strings.TrimPrefix(strings.TrimSpace(c.Names[0]), "/"))
	}
	seen := make(map[string]bool, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		alias := compose.CanonicalServiceAlias(serviceID, candidate)
		if alias == "" || seen[alias] {
			continue
		}
		seen[alias] = true
		out = append(out, alias)
	}
	return out
}

func composeContainerIsRunning(c podman.ContainerItem) bool {
	state := strings.ToLower(strings.TrimSpace(c.State))
	status := strings.ToLower(strings.TrimSpace(c.Status))
	return state == "running" || strings.HasPrefix(status, "up")
}

func mergeNetworkAliases(existing, desired []string) []string {
	seen := make(map[string]bool, len(existing)+len(desired))
	out := make([]string, 0, len(existing)+len(desired))
	for _, groups := range [][]string{existing, desired} {
		for _, alias := range groups {
			alias = strings.TrimSpace(alias)
			if alias == "" || seen[alias] {
				continue
			}
			seen[alias] = true
			out = append(out, alias)
		}
	}
	return out
}

func hasAllAliases(existing, desired []string) bool {
	if len(desired) == 0 {
		return true
	}
	set := make(map[string]bool, len(existing))
	for _, alias := range existing {
		set[alias] = true
	}
	for _, alias := range desired {
		if !set[alias] {
			return false
		}
	}
	return true
}

// attachComposeStackToGopodNet ensures every running member container of a
// Compose stack is attached to gopod-net with canonical, stack-unique aliases.
// Compose's injected default network already places containers on gopod-net
// with short aliases; in that case the container is reconnected once so the
// canonical aliases are registered while preserving existing per-stack aliases.
func (d *Deployer) attachComposeStackToGopodNet(ctx context.Context, s Service, projectName, composeYAML string, logLine func(string)) error {
	if d.podmanClient == nil {
		return nil
	}
	containers, err := d.podmanClient.GetContainers(ctx)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	services := compose.ExtractAllComposeServices(composeYAML)
	for _, c := range containers {
		if !isComposeStackMember(c, projectName, s.ID) || !composeContainerIsRunning(c) {
			continue
		}
		desired := composeMemberAliases(s.ID, projectName, c, services)
		if len(desired) == 0 {
			return fmt.Errorf("container %s has no resolvable compose service name", containerLabel(c))
		}
		inspect, err := d.podmanClient.InspectContainerFull(ctx, c.ID)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", containerLabel(c), err)
		}
		var existingAliases []string
		attached := false
		if inspect != nil {
			if netInfo, ok := inspect.NetworkSettings.Networks[composeIngressNetwork]; ok {
				attached = true
				existingAliases = netInfo.Aliases
			}
		}
		if attached && hasAllAliases(existingAliases, desired) {
			if logLine != nil {
				logLine(fmt.Sprintf("[OK] Compose container '%s' is attached to %s with alias %s.", containerLabel(c), composeIngressNetwork, strings.Join(desired, ", ")))
			}
			continue
		}
		aliases := mergeNetworkAliases(existingAliases, desired)
		if attached {
			if out, derr := d.runPodmanNetworkCommand(ctx, "network", "disconnect", composeIngressNetwork, c.ID); derr != nil {
				return fmt.Errorf("disconnect %s from %s: %w (%s)", containerLabel(c), composeIngressNetwork, derr, strings.TrimSpace(out))
			}
		}
		args := []string{"network", "connect"}
		for _, alias := range aliases {
			args = append(args, "--alias", alias)
		}
		args = append(args, composeIngressNetwork, c.ID)
		if out, cerr := d.runPodmanNetworkCommand(ctx, args...); cerr != nil {
			return fmt.Errorf("connect %s to %s: %w (%s)", containerLabel(c), composeIngressNetwork, cerr, strings.TrimSpace(out))
		}
		if logLine != nil {
			logLine(fmt.Sprintf("[OK] Attached Compose container '%s' to %s with aliases %s.", containerLabel(c), composeIngressNetwork, strings.Join(aliases, ", ")))
		}
	}
	return nil
}

func (d *Deployer) runPodmanNetworkCommand(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "podman", args...)
	d.setupCmdEnv(cmd)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

func containerLabel(c podman.ContainerItem) string {
	if len(c.Names) > 0 {
		if name := strings.TrimSpace(strings.TrimPrefix(c.Names[0], "/")); name != "" {
			return name
		}
	}
	if len(c.ID) > 12 {
		return c.ID[:12]
	}
	return c.ID
}

func isComposeStackMember(c podman.ContainerItem, projectName, serviceID string) bool {
	if c.Labels != nil && (c.Labels["com.docker.compose.project"] == projectName ||
		c.Labels["io.podman.compose.project"] == projectName ||
		(serviceID != "" && c.Labels["io.gopod.service"] == serviceID)) {
		return true
	}
	if len(c.Names) > 0 {
		name := strings.TrimPrefix(c.Names[0], "/")
		if strings.HasPrefix(name, projectName+"_") || strings.HasPrefix(name, projectName+"-") {
			return true
		}
	}
	return false
}
