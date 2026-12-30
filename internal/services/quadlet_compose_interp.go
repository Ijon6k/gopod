package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// buildServiceEnvMap builds a lookup table of service environment variables for
// Compose variable interpolation (${VAR:-default}, ${VAR:?err}, $VAR).
func buildServiceEnvMap(s Service) map[string]string {
	m := make(map[string]string, len(s.EnvVars))
	for _, env := range s.EnvVars {
		k := strings.TrimSpace(env.Key)
		if k == "" || strings.HasPrefix(k, "#") {
			continue
		}
		m[k] = env.Value
	}
	return m
}

// InterpolateComposeString expands Docker/Podman Compose variable expressions:
//   - $$              -> literal $
//   - ${VAR:-default} -> value if set and non-empty, else default
//   - ${VAR-default}  -> value if set (even empty), else default
//   - ${VAR:?err}     -> value if set and non-empty, else error
//   - ${VAR?err}      -> value if set, else error
//   - ${VAR:+alt}     -> alt if set and non-empty, else ""
//   - ${VAR+alt}      -> alt if set, else ""
//   - ${VAR} / $VAR   -> value if set, else ""
func InterpolateComposeString(raw string, envMap map[string]string) (string, error) {
	if !strings.Contains(raw, "$") {
		return raw, nil
	}

	var b strings.Builder
	b.Grow(len(raw))

	for i := 0; i < len(raw); i++ {
		if raw[i] != '$' {
			b.WriteByte(raw[i])
			continue
		}
		if i+1 >= len(raw) {
			b.WriteByte('$')
			continue
		}
		next := raw[i+1]
		if next == '$' {
			b.WriteByte('$')
			i++
			continue
		}
		if next == '{' {
			// Find matching '}' supporting simple nested braces
			depth := 1
			end := -1
			for j := i + 2; j < len(raw); j++ {
				if raw[j] == '{' {
					depth++
				} else if raw[j] == '}' {
					depth--
					if depth == 0 {
						end = j
						break
					}
				}
			}
			if end < 0 {
				// Unclosed brace: preserve literally so AST validator can flag it
				b.WriteString(raw[i:])
				break
			}
			expr := raw[i+2 : end]
			expanded, err := evalComposeVarExpr(expr, envMap)
			if err != nil {
				return "", err
			}
			b.WriteString(expanded)
			i = end
			continue
		}
		if isVarNameStart(next) {
			j := i + 1
			for j < len(raw) && isVarNameChar(raw[j]) {
				j++
			}
			name := raw[i+1 : j]
			if val, ok := envMap[name]; ok {
				b.WriteString(val)
			}
			i = j - 1
			continue
		}
		b.WriteByte('$')
	}

	return b.String(), nil
}

func evalComposeVarExpr(expr string, envMap map[string]string) (string, error) {
	// Parse variable name up to first operator (: or - or ? or +)
	splitIdx := -1
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if c == ':' || c == '-' || c == '?' || c == '+' {
			splitIdx = i
			break
		}
	}
	if splitIdx < 0 {
		if val, ok := envMap[expr]; ok {
			return val, nil
		}
		return "", nil
	}

	name := expr[:splitIdx]
	rest := expr[splitIdx:]
	val, isSet := envMap[name]

	switch {
	case strings.HasPrefix(rest, ":-"):
		if isSet && val != "" {
			return val, nil
		}
		return InterpolateComposeString(rest[2:], envMap)
	case strings.HasPrefix(rest, "-"):
		if isSet {
			return val, nil
		}
		return InterpolateComposeString(rest[1:], envMap)
	case strings.HasPrefix(rest, ":?"):
		if isSet && val != "" {
			return val, nil
		}
		msg := strings.TrimSpace(rest[2:])
		if msg == "" {
			msg = "required variable is unset or empty"
		}
		return "", fmt.Errorf("compose variable %s: %s", name, msg)
	case strings.HasPrefix(rest, "?"):
		if isSet {
			return val, nil
		}
		msg := strings.TrimSpace(rest[1:])
		if msg == "" {
			msg = "required variable is unset"
		}
		return "", fmt.Errorf("compose variable %s: %s", name, msg)
	case strings.HasPrefix(rest, ":+"):
		if isSet && val != "" {
			return InterpolateComposeString(rest[2:], envMap)
		}
		return "", nil
	case strings.HasPrefix(rest, "+"):
		if isSet {
			return InterpolateComposeString(rest[1:], envMap)
		}
		return "", nil
	default:
		if isSet {
			return val, nil
		}
		return "", nil
	}
}

func isVarNameStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isVarNameChar(c byte) bool {
	return isVarNameStart(c) || (c >= '0' && c <= '9')
}

// resolveComposeWorkspaceHostDir computes the host-side cloned workspace
// directory for Git-backed Compose services, reusing HOST_DATA_DIR mapping when
// GOPOD runs inside a container. Returns "" for non-Git inline Compose services.
func resolveComposeWorkspaceHostDir(dataDir string, s Service) string {
	if !isGitCompose(s) || strings.TrimSpace(dataDir) == "" {
		return ""
	}
	projectName := s.ID
	if projectName == "" {
		projectName = GenerateContainerName(s.ProjectID, s.Name)
	}
	composeDir := filepath.Join(dataDir, "compose", s.ProjectID, projectName)
	codeDir := filepath.Join(composeDir, "code")
	workingDir := codeDir
	if relPath := strings.TrimSpace(s.ComposePath); relPath != "" {
		if cleanRel, err := validateComposeRelPath(relPath); err == nil {
			dirPart := filepath.Dir(cleanRel)
			if dirPart != "." && dirPart != "" {
				workingDir = filepath.Join(codeDir, dirPart)
			}
		}
	}

	absData, err1 := filepath.Abs(filepath.Clean(dataDir))
	absWorking, err2 := filepath.Abs(filepath.Clean(workingDir))
	if err1 != nil || err2 != nil {
		return ""
	}
	if hostDataDir := strings.TrimSpace(os.Getenv("HOST_DATA_DIR")); hostDataDir != "" {
		relWorking, err := filepath.Rel(absData, absWorking)
		if err != nil || strings.HasPrefix(relWorking, "..") {
			return ""
		}
		return filepath.Join(hostDataDir, relWorking)
	}
	return absWorking
}

// normalizeQuadletVolume converts a Compose volume spec (src:dst[:opts]) into a
// valid Podman Quadlet Volume= value:
//   - Resolves relative ./ bind paths against workspaceHostDir for Git-backed Compose.
//   - Parses comma-separated mount options cleanly so existing SELinux options
//     (z, Z, relabel=*) are preserved and never produce invalid :ro,z:Z syntax.
func normalizeQuadletVolume(rawVol string, workspaceHostDir string) string {
	vol := strings.TrimSpace(rawVol)
	if vol == "" {
		return ""
	}
	if !strings.Contains(vol, ":") {
		return fmt.Sprintf("%s:%s:Z", SanitizeQuadletSlug(vol), vol)
	}

	parts := strings.SplitN(vol, ":", 3)
	src := strings.TrimSpace(parts[0])
	dst := strings.TrimSpace(parts[1])
	opts := ""
	if len(parts) == 3 {
		opts = strings.TrimSpace(parts[2])
	}

	// Resolve relative bind mounts for Git-backed Compose services
	if workspaceHostDir != "" && (src == "." || strings.HasPrefix(src, "./")) {
		cleanSrc := filepath.Clean(src)
		if cleanSrc == "." {
			src = workspaceHostDir
		} else if !strings.HasPrefix(cleanSrc, "..") {
			src = filepath.Join(workspaceHostDir, cleanSrc)
		}
	}

	if opts == "" {
		return fmt.Sprintf("%s:%s:Z", src, dst)
	}

	hasSELinuxOpt := false
	var cleanOpts []string
	for _, tok := range strings.Split(opts, ",") {
		t := strings.TrimSpace(tok)
		if t == "" {
			continue
		}
		if t == "z" || t == "Z" || strings.HasPrefix(strings.ToLower(t), "relabel=") {
			hasSELinuxOpt = true
		}
		cleanOpts = append(cleanOpts, t)
	}
	if !hasSELinuxOpt {
		cleanOpts = append(cleanOpts, "Z")
	}
	return fmt.Sprintf("%s:%s:%s", src, dst, strings.Join(cleanOpts, ","))
}

// resolveQuadletDirs returns (systemdDirInContainer, hostQuadletDir) where
// hostQuadletDir is the path visible to the host's systemd user manager (used
// inside EnvironmentFile= directives).
func resolveQuadletDirs() (string, string) {
	systemdDir := strings.TrimSpace(os.Getenv("QUADLET_DIR"))
	if systemdDir == "" {
		if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
			systemdDir = filepath.Join(homeDir, ".config", "containers", "systemd")
		}
	}
	hostDir := strings.TrimSpace(os.Getenv("QUADLET_HOST_DIR"))
	if hostDir == "" {
		// When GOPOD runs inside a container with host ~/.config/containers/systemd
		// mounted at /root/.config/containers/systemd, emit systemd's %h specifier
		// so host rootless `systemctl --user` resolves the real user home directory.
		if systemdDir == "/root/.config/containers/systemd" {
			if _, err := os.Stat("/run/.containerenv"); err == nil {
				hostDir = "%h/.config/containers/systemd"
			} else if _, err := os.Stat("/.dockerenv"); err == nil {
				hostDir = "%h/.config/containers/systemd"
			}
		}
		if hostDir == "" {
			hostDir = systemdDir
		}
	}
	return systemdDir, hostDir
}

// quadletEnvFilePath returns the host-visible EnvironmentFile= path for a unit stem.
func quadletEnvFilePath(unitStem string) string {
	_, hostDir := resolveQuadletDirs()
	if hostDir == "" || unitStem == "" {
		return ""
	}
	return filepath.Join(hostDir, fmt.Sprintf("%s.env", unitStem))
}
