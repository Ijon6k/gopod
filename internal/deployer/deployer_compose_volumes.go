package deployer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ijon6k/gopod/internal/podman"
)

// configFileExts lists common config/script/cert file extensions for relative
// bind mounts so GOPOD never turns a missing config file path (e.g. ./nginx.conf)
// into an empty directory.
var configFileExts = map[string]bool{
	".conf": true, ".cnf": true, ".yml": true, ".yaml": true,
	".json": true, ".toml": true, ".sql": true, ".env": true,
	".ini": true, ".crt": true, ".pem": true, ".key": true,
	".txt": true, ".xml": true, ".html": true, ".js": true,
	".ts": true, ".sh": true, ".db": true, ".sqlite": true,
}

type composeVolumeEntry struct {
	Type   string
	Source string
}

// extractComposeVolumeSources parses short-form and long-form volume specs from a Compose YAML.
func extractComposeVolumeSources(composeYAML string) ([]composeVolumeEntry, error) {
	var doc struct {
		Services map[string]struct {
			Volumes []any `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(composeYAML), &doc); err != nil {
		return nil, err
	}

	var entries []composeVolumeEntry
	for _, svc := range doc.Services {
		for _, raw := range svc.Volumes {
			switch v := raw.(type) {
			case string:
				src := parseShortVolumeSource(v)
				if src != "" {
					entries = append(entries, composeVolumeEntry{Source: src})
				}
			case map[string]any:
				volType, _ := v["type"].(string)
				src, _ := v["source"].(string)
				src = strings.TrimSpace(src)
				if src != "" {
					entries = append(entries, composeVolumeEntry{
						Type:   strings.ToLower(strings.TrimSpace(volType)),
						Source: src,
					})
				}
			}
		}
	}
	return entries, nil
}

func parseShortVolumeSource(spec string) string {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, ":")
	if len(parts) < 2 {
		// Anonymous container volume (e.g. "/data") has no host source.
		return ""
	}
	return strings.TrimSpace(parts[0])
}

func isRelativeWorkspaceSource(source, volType string) bool {
	if source == "." || source == ".." ||
		strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") {
		return true
	}
	if !strings.HasPrefix(source, "/") && !strings.HasPrefix(source, "~") {
		if volType == "bind" || strings.Contains(source, "/") || strings.Contains(source, `\`) {
			return true
		}
	}
	return false
}

// prepareComposeVolumes validates all declared volume sources against GOPOD's host
// security policy and safely pre-creates missing relative workspace directories
// strictly inside composeDir. Absolute host paths are never auto-created.
func prepareComposeVolumes(composeDir, composeYAML string, logLine func(string)) error {
	return validateOrPrepareComposeVolumes(composeDir, composeYAML, true, logLine)
}

func validateOrPrepareComposeVolumes(composeDir, composeYAML string, createDirs bool, logLine func(string)) error {
	entries, err := extractComposeVolumeSources(composeYAML)
	if err != nil {
		// Let podman-compose report syntax errors directly if YAML is malformed.
		return nil //nolint:nilerr // best-effort walk: unreadable entries are skipped by design
	}

	absBase, err := filepath.Abs(filepath.Clean(composeDir))
	if err != nil {
		return fmt.Errorf("resolve compose workspace dir: %w", err)
	}
	if realBase, err := filepath.EvalSymlinks(absBase); err == nil {
		absBase = realBase
	}

	seen := make(map[string]bool)
	for _, entry := range entries {
		if strings.Contains(entry.Source, "$") {
			return fmt.Errorf("restricted volume mount: variable interpolation is not allowed in compose volume source %q", entry.Source)
		}

		if !isRelativeWorkspaceSource(entry.Source, entry.Type) {
			if err := podman.ValidateVolumeSource(entry.Source); err != nil {
				return fmt.Errorf("invalid volume mount: %w", err)
			}
			if warn := podman.VolumeSourceWarning(entry.Source); warn != "" && logLine != nil {
				logLine(fmt.Sprintf("[WARN] Volume mount %q: %s", entry.Source, warn))
			}
			continue
		}

		cleanRel := filepath.Clean(entry.Source)
		target := filepath.Join(absBase, cleanRel)

		relCheck, err := filepath.Rel(absBase, target)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || strings.Contains(entry.Source, `\`) {
			return fmt.Errorf("volume mount %q escapes service workspace directory", entry.Source)
		}
		if err := ensureNoSymlinkEscape(absBase, relCheck); err != nil {
			return err
		}
		// Validate the relative source itself (not the absolute /app/data/... workspace path)
		// because relative paths proven inside absBase are legitimately hosted under
		// GOPOD's compose workspace directory.
		if err := podman.ValidateVolumeSource(cleanRel); err != nil {
			return fmt.Errorf("invalid volume mount: %w", err)
		}
		if warn := podman.VolumeSourceWarning(cleanRel); warn != "" && logLine != nil {
			logLine(fmt.Sprintf("[WARN] Volume mount %q: %s", entry.Source, warn))
		}
		if relCheck == "." || !createDirs {
			continue
		}

		if seen[target] {
			continue
		}
		seen[target] = true

		if _, statErr := os.Lstat(target); statErr == nil {
			continue
		}

		ext := strings.ToLower(filepath.Ext(target))
		if configFileExts[ext] {
			if logLine != nil {
				logLine(fmt.Sprintf("[WARN] Relative file mount %s does not exist in workspace; skipping auto-mkdir", entry.Source))
			}
			continue
		}

		if err := os.MkdirAll(target, 0755); err != nil {
			return fmt.Errorf("create workspace volume directory %q: %w", entry.Source, err)
		}
		if logLine != nil {
			logLine(fmt.Sprintf("[INFO] Prepared workspace directory: ./%s", filepath.ToSlash(relCheck)))
		}
	}
	return nil
}

func ensureNoSymlinkEscape(absBase, relPath string) error {
	cur := absBase
	for _, part := range strings.Split(relPath, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				break
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("workspace volume path %q traverses a symlink", relPath)
		}
	}
	return nil
}

// resolveHostComposeContent rewrites relative ./ workspace volume sources to
// HOST_DATA_DIR-backed absolute host paths when gopod runs inside a container
// talking to the host Podman socket.
func resolveHostComposeContent(dataDir, composeDir, composeYAML string) string {
	hostDataDir := strings.TrimSpace(os.Getenv("HOST_DATA_DIR"))
	if hostDataDir == "" {
		return composeYAML
	}
	absData, err1 := filepath.Abs(filepath.Clean(dataDir))
	absCompose, err2 := filepath.Abs(filepath.Clean(composeDir))
	if err1 != nil || err2 != nil {
		return composeYAML
	}
	relCompose, err := filepath.Rel(absData, absCompose)
	if err != nil || strings.HasPrefix(relCompose, "..") {
		return composeYAML
	}
	hostComposeDir := filepath.Join(hostDataDir, relCompose)

	var doc map[string]any
	if err := yaml.Unmarshal([]byte(composeYAML), &doc); err != nil || doc == nil {
		return composeYAML
	}
	services, ok := doc["services"].(map[string]any)
	if !ok {
		return composeYAML
	}
	changed := false
	for _, rawSvc := range services {
		svcMap, ok := rawSvc.(map[string]any)
		if !ok {
			continue
		}
		vols, ok := svcMap["volumes"].([]any)
		if !ok {
			continue
		}
		for i, rawVol := range vols {
			switch v := rawVol.(type) {
			case string:
				parts := strings.SplitN(strings.TrimSpace(v), ":", 2)
				src := strings.TrimSpace(parts[0])
				if len(parts) == 2 && (src == "." || strings.HasPrefix(src, "./")) {
					relSrc := filepath.Clean(src)
					rewritten := hostComposeDir
					if relSrc != "." {
						rewritten = filepath.Join(hostComposeDir, relSrc)
					}
					vols[i] = rewritten + ":" + parts[1]
					changed = true
				}
			case map[string]any:
				volType, _ := v["type"].(string)
				if rawSrc, ok := v["source"].(string); ok && isRelativeWorkspaceSource(strings.TrimSpace(rawSrc), strings.ToLower(strings.TrimSpace(volType))) {
					relSrc := filepath.Clean(strings.TrimSpace(rawSrc))
					if relSrc == "." {
						v["source"] = hostComposeDir
					} else {
						v["source"] = filepath.Join(hostComposeDir, relSrc)
					}
					changed = true
				}
			}
		}
	}
	if !changed {
		return composeYAML
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return composeYAML
	}
	return string(out)
}
