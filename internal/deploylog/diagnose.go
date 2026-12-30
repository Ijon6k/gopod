package deploylog

import (
	"fmt"
	"regexp"
	"strings"
)

// Diagnostic describes a high-confidence deployment failure cause and an actionable fix.
type Diagnostic struct {
	Code    string `json:"code"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Action  string `json:"action"`
	Detail  string `json:"detail,omitempty"`
}

var (
	reStatfsMissing     = regexp.MustCompile(`statfs\s+([^:]+):\s*no such file or directory`)
	reMissingEnvPy      = regexp.MustCompile(`RuntimeError:\s*([A-Z][A-Z0-9_]*)\s+is required`)
	reMissingEnvCompose = regexp.MustCompile(`(?:variable|environment variable)\s+['"]?([A-Z][A-Z0-9_]*)['"]?\s+is not set`)
	reRegistryImage     = regexp.MustCompile(`(?:docker://|pull\s+)([a-zA-Z0-9._-]+(?::\d+)?/[^\s:'"]+|[a-zA-Z0-9._-]+:[a-zA-Z0-9._-]+)`)
	rePortConflict      = regexp.MustCompile(`(?:address already in use|cannot listen on the TCP port)[^\d]*(\d{2,5})?`)
	reMissingImageRef   = regexp.MustCompile(`(?:manifest unknown|image not known|not found: manifest)`)
	reImagePulling      = regexp.MustCompile(`(?:Trying to pull|pulling)\s+([a-zA-Z0-9._/-]+(?::[a-zA-Z0-9._-]+)?)`)
)

// Diagnose inspects deployment log lines from a failed rollout and returns
// deterministic, high-confidence troubleshooting hints. It must only be called
// when a deployment has actually failed so healthy rollouts never produce
// false-positive tips.
func Diagnose(lines []string) []Diagnostic {
	if len(lines) == 0 {
		return nil
	}

	var diags []Diagnostic
	seen := make(map[string]struct{})
	add := func(d Diagnostic) {
		key := d.Code + "\x00" + d.Detail
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		diags = append(diags, d)
	}

	var lastPulledImage string

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		// Skip already-emitted hint lines to avoid recursive re-matching.
		if strings.Contains(line, "[HINT]") {
			continue
		}

		lower := strings.ToLower(line)

		if m := reImagePulling.FindStringSubmatch(line); len(m) > 1 {
			lastPulledImage = strings.TrimRight(m[1], ".")
		}

		// 1. Missing host bind-mount file or directory (Podman does not auto-create missing bind targets)
		if m := reStatfsMissing.FindStringSubmatch(line); len(m) > 1 {
			fullPath := strings.TrimSpace(m[1])
			displayPath := shortenComposePath(fullPath)
			add(Diagnostic{
				Code:    "MISSING_BIND_MOUNT",
				Title:   "Missing bind-mount file or directory",
				Summary: fmt.Sprintf("Host path '%s' does not exist. Podman does not auto-create missing bind-mount targets.", displayPath),
				Action:  "Verify the file is committed to your Git repository (check .gitignore), or switch this mount to a named volume.",
				Detail:  displayPath,
			})
			continue
		}

		// 2. Missing required environment variable in Compose interpolation
		if m := reMissingEnvPy.FindStringSubmatch(line); len(m) > 1 {
			v := m[1]
			add(Diagnostic{
				Code:    "MISSING_ENV_VAR",
				Title:   "Missing required environment variable",
				Summary: fmt.Sprintf("Variable '%s' is required by your Compose manifest but is not defined.", v),
				Action:  fmt.Sprintf("Add '%s' in the service Environment tab and redeploy.", v),
				Detail:  v,
			})
			continue
		}
		if m := reMissingEnvCompose.FindStringSubmatch(line); len(m) > 1 {
			v := m[1]
			add(Diagnostic{
				Code:    "MISSING_ENV_VAR",
				Title:   "Missing required environment variable",
				Summary: fmt.Sprintf("Variable '%s' is not set for Compose interpolation.", v),
				Action:  fmt.Sprintf("Add '%s' in the service Environment tab and redeploy.", v),
				Detail:  v,
			})
			continue
		}

		// 3. Private container registry authentication failure
		if strings.Contains(lower, "unable to retrieve auth token") ||
			strings.Contains(lower, "invalid username/password: unauthorized") ||
			strings.Contains(lower, "requested access to the resource is denied") ||
			strings.Contains(lower, "authentication required") {
			host := ""
			if m := reRegistryImage.FindStringSubmatch(line); len(m) > 1 {
				host = extractRegistryHost(m[1])
			} else if lastPulledImage != "" {
				host = extractRegistryHost(lastPulledImage)
			}
			summary := "Registry rejected the image pull as unauthorized."
			if host != "" {
				summary = fmt.Sprintf("Registry '%s' rejected the image pull as unauthorized.", host)
			}
			add(Diagnostic{
				Code:    "REGISTRY_UNAUTHORIZED",
				Title:   "Registry authentication failed",
				Summary: summary,
				Action:  "Add or update valid credentials under Credentials -> Container Registries and verify token read permissions.",
				Detail:  host,
			})
			continue
		}

		// 4. Host port already in use
		if strings.Contains(lower, "address already in use") || strings.Contains(lower, "cannot listen on the tcp port") {
			port := ""
			if m := rePortConflict.FindStringSubmatch(lower); len(m) > 1 && m[1] != "" {
				port = m[1]
			}
			summary := "The requested host port is already bound by another process or container."
			if port != "" {
				summary = fmt.Sprintf("Host port %s is already bound by another process or container.", port)
			}
			add(Diagnostic{
				Code:    "PORT_CONFLICT",
				Title:   "Host port conflict",
				Summary: summary,
				Action:  "Remap the published host port in your service or Compose configuration, or stop the conflicting workload.",
				Detail:  port,
			})
			continue
		}

		// 5. Git clone / authentication failure
		if strings.Contains(lower, "repository not found") ||
			strings.Contains(lower, "permission denied (publickey)") ||
			strings.Contains(lower, "could not read username") ||
			(strings.Contains(lower, "authentication failed") && strings.Contains(lower, "git")) ||
			strings.Contains(lower, "fatal: unable to access") {
			add(Diagnostic{
				Code:    "GIT_AUTH_FAILED",
				Title:   "Git repository access failed",
				Summary: "Unable to authenticate or reach the configured Git repository.",
				Action:  "Check your GitHub App installation, SSH Deploy Key, or Git Access Token under Credentials, and confirm the repository URL and branch.",
			})
			continue
		}

		// 6. Image or manifest tag not found
		if reMissingImageRef.MatchString(lower) {
			ref := lastPulledImage
			summary := "The requested container image or tag does not exist in the registry."
			if ref != "" {
				summary = fmt.Sprintf("Image '%s' was not found in the registry.", ref)
			}
			add(Diagnostic{
				Code:    "IMAGE_NOT_FOUND",
				Title:   "Container image not found",
				Summary: summary,
				Action:  "Verify the image name, tag, and CPU architecture (amd64/arm64) in your manifest.",
				Detail:  ref,
			})
			continue
		}

		// 7. Out-of-memory kill
		if strings.Contains(lower, "oomkilled") ||
			strings.Contains(lower, "exit code 137") ||
			strings.Contains(lower, "exit status 137") ||
			strings.Contains(lower, "killed by oom") {
			add(Diagnostic{
				Code:    "OOM_KILLED",
				Title:   "Container terminated due to memory limit",
				Summary: "The process exited with code 137 (OOMKilled).",
				Action:  "Increase the container memory limit or review application memory usage during startup.",
			})
			continue
		}

		// 8. Readiness / healthcheck timeout
		if strings.Contains(lower, "healthcheck failed") ||
			strings.Contains(lower, "readiness probe timed out") ||
			strings.Contains(lower, "did not become healthy") {
			add(Diagnostic{
				Code:    "HEALTHCHECK_TIMEOUT",
				Title:   "Service healthcheck did not pass",
				Summary: "The workload started but failed to report healthy before the timeout expired.",
				Action:  "Open the service Containers and Logs tabs to inspect startup errors or adjust the healthcheck endpoint/timeout.",
			})
			continue
		}
	}

	return diags
}

// FormatHints converts diagnostics into concise structured [HINT] log lines.
func FormatHints(diags []Diagnostic) []string {
	if len(diags) == 0 {
		return nil
	}
	out := make([]string, 0, len(diags))
	for _, d := range diags {
		out = append(out, fmt.Sprintf("[HINT] %s: %s %s", d.Title, d.Summary, d.Action))
	}
	return out
}

func shortenComposePath(full string) string {
	if idx := strings.Index(full, "/code/"); idx >= 0 && idx+len("/code/") < len(full) {
		return "./" + full[idx+len("/code/"):]
	}
	return full
}

func extractRegistryHost(imageRef string) string {
	trimmed := strings.TrimSpace(imageRef)
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) == 2 && (strings.Contains(parts[0], ".") || strings.Contains(parts[0], ":") || parts[0] == "localhost") {
		return parts[0]
	}
	return ""
}
