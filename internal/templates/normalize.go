package templates

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var dockerSocketSources = map[string]bool{
	"/var/run/docker.sock":        true,
	"/run/docker.sock":            true,
	"/var/run/podman/podman.sock": true,
	"/run/podman/podman.sock":     true,
	"/run/podman/podman.sock.ro":  true,
}

// Normalize renders {{VAR}} placeholders, parses the compose file, applies
// deterministic Podman compatibility rewrites, and returns warnings/changes.
func Normalize(compose string, env map[string]string, socketPath string) (PreviewResult, error) {
	res := PreviewResult{Warnings: []string{}, Changes: []string{}, Missing: []string{}, Socket: socketPath}
	if strings.TrimSpace(compose) == "" {
		return res, fmt.Errorf("compose template is empty")
	}

	// Collect placeholders; render provided environment values.
	rendered := compose
	for key, val := range env {
		rendered = strings.ReplaceAll(rendered, "{{"+key+"}}", val)
	}
	// Detect leftover placeholders.
	seenMissing := map[string]bool{}
	for {
		start := strings.Index(rendered, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(rendered[start+2:], "}}")
		if end < 0 {
			break
		}
		key := strings.TrimSpace(rendered[start+2 : start+2+end])
		if key != "" && !seenMissing[key] {
			seenMissing[key] = true
			res.Missing = append(res.Missing, key)
		}
		// Avoid infinite loop if a placeholder value itself contains braces.
		rendered = rendered[:start] + "\x00PLACEHOLDER\x00" + rendered[start+2+end+2:]
	}
	sort.Strings(res.Missing)
	rendered = strings.ReplaceAll(rendered, "\x00PLACEHOLDER\x00", "")

	var doc map[string]any
	if err := yaml.Unmarshal([]byte(rendered), &doc); err != nil {
		return res, fmt.Errorf("invalid compose YAML: %w", err)
	}
	if doc == nil {
		return res, fmt.Errorf("compose template is empty")
	}
	if _, ok := doc["version"]; ok {
		delete(doc, "version")
		res.Changes = append(res.Changes, "Removed obsolete compose version field")
	}

	if services, ok := doc["services"].(map[string]any); ok {
		names := make([]string, 0, len(services))
		for name := range services {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			svc, ok := services[name].(map[string]any)
			if !ok {
				continue
			}
			normalizeService(name, svc, socketPath, &res)
		}
	} else {
		res.Warnings = append(res.Warnings, "No services block found in compose template")
	}

	out, err := yaml.Marshal(doc)
	if err != nil {
		return res, fmt.Errorf("encode normalized compose: %w", err)
	}
	res.Compose = string(out)
	res.Diff = simpleDiff(rendered, res.Compose)
	return res, nil
}

func normalizeService(name string, svc map[string]any, socketPath string, res *PreviewResult) {
	if volumes, ok := svc["volumes"].([]any); ok {
		for i, raw := range volumes {
			entry, ok := raw.(string)
			if !ok {
				continue
			}
			parts := strings.Split(entry, ":")
			if len(parts) < 2 {
				continue
			}
			source := parts[0]
			if dockerSocketSources[source] || strings.HasSuffix(source, "/docker.sock") {
				if socketPath == "" {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: mounts a container runtime socket but no active Podman socket was detected", name))
					continue
				}
				if source != socketPath {
					parts[0] = socketPath
					volumes[i] = strings.Join(parts, ":")
					res.Changes = append(res.Changes, fmt.Sprintf("%s: rewritten socket mount %s -> %s (destination preserved)", name, source, socketPath))
				}
				if strings.Contains(entry, ":ro") || strings.Contains(entry, ",ro") {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: :ro on a runtime socket does not make the API read-only; use filters or a proxy for read-only access", name))
				}
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: mounting the Podman socket grants control over the host container engine", name))
			}
		}
		svc["volumes"] = volumes
	}
	if networkMode, ok := svc["network_mode"].(string); ok && strings.HasPrefix(networkMode, "service:") {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s: network_mode service:%s may not be supported by every compose provider", name, strings.TrimPrefix(networkMode, "service:")))
	}
	if _, ok := svc["build"]; ok {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s: build is not supported for image-based deployment; push an image and replace build with image", name))
	}
	for _, key := range []string{"extends", "include", "volumes_from", "external_links", "secrets", "configs", "runtime", "devices", "privileged", "deploy"} {
		if _, ok := svc[key]; ok {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s is not fully portable to rootless Podman; review before deploying", name, key))
		}
	}
	if ports, ok := svc["ports"].([]any); ok {
		for _, raw := range ports {
			p, ok := raw.(string)
			if !ok {
				continue
			}
			hostPart := p
			if idx := strings.Index(p, ":"); idx >= 0 {
				hostPart = p[:idx]
			}
			hostPart = strings.Split(hostPart, "/")[0]
			if port, err := strconv.Atoi(hostPart); err == nil && port > 0 && port < 1024 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: host port %d is below 1024 and may require elevated privileges on rootless Podman", name, port))
			}
		}
	}
}

func simpleDiff(before, after string) string {
	if strings.TrimSpace(before) == strings.TrimSpace(after) {
		return ""
	}
	var out strings.Builder
	out.WriteString("--- template\n+++ normalized\n")
	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")
	maxLen := len(beforeLines)
	if len(afterLines) > maxLen {
		maxLen = len(afterLines)
	}
	for i := 0; i < maxLen; i++ {
		var b, a string
		if i < len(beforeLines) {
			b = beforeLines[i]
		}
		if i < len(afterLines) {
			a = afterLines[i]
		}
		if strings.TrimSpace(b) == strings.TrimSpace(a) {
			continue
		}
		if strings.TrimSpace(b) != "" {
			out.WriteString("- " + b + "\n")
		}
		if strings.TrimSpace(a) != "" {
			out.WriteString("+ " + a + "\n")
		}
	}
	return out.String()
}
