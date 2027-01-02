package podman

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// reservedVolumePrefixes are absolute host paths that trigger a non-blocking
// warning for tenant workloads: kernel and device-control virtual filesystems,
// verified boot artifacts, and the host runtime/config directories. Operators
// decide whether to bind them; GOPOD only warns and logs the decision.
var reservedVolumePrefixes = []string{
	"/proc", "/sys", "/dev", "/boot", "/run", "/var/run", "/etc", "/root",
}

// reservedVolumeBases identify runtime sockets regardless of how the
// installation path is overridden via PODMAN_SOCKET/CONTAINER_HOST.
var reservedVolumeBases = []string{
	"podman.sock", "docker.sock", "containerd.sock",
	"containerd-containerd.sock", "buildkit-containerd-sock",
}

// ValidateVolumeSource validates only the syntactic shape of a bind mount
// source. Host-path policy (system directories, runtime sockets, control-plane
// data) is surfaced as a warning by VolumeSourceWarning so operators can run
// trusted workloads without GOPOD refusing their mounts.
func ValidateVolumeSource(source string) error {
	if strings.ContainsAny(source, "\x00\n\r:") {
		return errors.New("volume source contains invalid characters or colons")
	}
	src := strings.TrimSpace(source)
	if src == "" {
		return errors.New("volume source is empty")
	}
	// Named volumes contain no path separators and are managed by the engine.
	if !strings.Contains(src, "/") && !strings.Contains(src, `\`) && src != "." && src != ".." {
		return nil
	}
	// Control-plane paths are always rejected; sensitive host paths warn for
	// admins and are rejected for non-admin workloads by callers.
	if err := controlPlaneVolumeError(src); err != nil {
		return err
	}
	return nil
}

func controlPlaneVolumeError(src string) error {
	clean := filepath.Clean(src)
	abs, _ := filepath.Abs(clean)
	controlPlaneExact := []string{"/app/data"}
	for _, envName := range []string{"GOPOD_DATA_DIR", "HOST_DATA_DIR", "QUADLET_DIR"} {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			controlPlaneExact = append(controlPlaneExact, filepath.Clean(v))
		}
	}
	if dbPath := strings.TrimSpace(os.Getenv("GOPOD_DB_PATH")); dbPath != "" {
		controlPlaneExact = append(controlPlaneExact, filepath.Dir(filepath.Clean(dbPath)))
	}
	for _, cp := range controlPlaneExact {
		if cp == "" || cp == "." || cp == "/" {
			continue
		}
		if clean == cp || strings.HasPrefix(clean, cp+"/") ||
			(abs != "" && (abs == cp || strings.HasPrefix(abs, cp+"/"))) {
			return fmt.Errorf("volume mount %q exposes GOPOD control-plane storage", src)
		}
	}
	for _, sub := range []string{"/.local/share/gopod", "/.config/containers/systemd", "/.config/gopod"} {
		for _, candidate := range []string{clean, abs} {
			if candidate == "" {
				continue
			}
			if strings.HasSuffix(candidate, sub) || strings.Contains(candidate, sub+"/") {
				return fmt.Errorf("volume mount %q exposes a GOPOD control-plane directory", src)
			}
		}
	}
	return nil
}

// IsSensitiveHostVolumeSource returns a human-readable reason if source binds
// a sensitive host path or runtime socket (allowed only for admins with warning).
func IsSensitiveHostVolumeSource(source string) string {
	return VolumeSourceWarning(source)
}

// VolumeSourceWarning returns a human-readable, non-blocking warning for host
// paths that are risky to bind (system directories, host root, home directory
// references, runtime sockets, or GOPOD control-plane storage). It returns an
// empty string for ordinary paths and named volumes.
func VolumeSourceWarning(source string) string {
	src := strings.TrimSpace(source)
	if src == "" || strings.ContainsAny(src, "\x00\n\r:") {
		return ""
	}
	if !strings.Contains(src, "/") && !strings.Contains(src, `\`) && src != "." && src != ".." {
		return ""
	}
	if strings.HasPrefix(src, "~") {
		return fmt.Sprintf("home directory reference %q may not resolve as expected inside the container", src)
	}
	clean := filepath.Clean(src)
	abs, _ := filepath.Abs(clean)
	if clean == "/" || abs == "/" {
		return fmt.Sprintf("mounting host root %q exposes the entire host filesystem", src)
	}
	base := strings.ToLower(filepath.Base(clean))
	for _, name := range reservedVolumeBases {
		if base == name || strings.HasSuffix(base, "."+name) {
			return fmt.Sprintf("runtime socket %q grants control over the host container engine", src)
		}
	}
	for _, prefix := range reservedVolumePrefixes {
		if clean == prefix || strings.HasPrefix(clean, prefix+"/") ||
			(abs != "" && (abs == prefix || strings.HasPrefix(abs, prefix+"/"))) {
			return fmt.Sprintf("host system path %q may expose host runtime or configuration files", src)
		}
	}
	controlPlaneExact := []string{"/app/data"}
	for _, envName := range []string{"GOPOD_DATA_DIR", "HOST_DATA_DIR", "QUADLET_DIR"} {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			controlPlaneExact = append(controlPlaneExact, filepath.Clean(v))
		}
	}
	if dbPath := strings.TrimSpace(os.Getenv("GOPOD_DB_PATH")); dbPath != "" {
		controlPlaneExact = append(controlPlaneExact, filepath.Dir(filepath.Clean(dbPath)))
	}
	for _, cp := range controlPlaneExact {
		if cp == "" || cp == "." || cp == "/" {
			continue
		}
		if clean == cp || strings.HasPrefix(clean, cp+"/") ||
			(abs != "" && (abs == cp || strings.HasPrefix(abs, cp+"/"))) {
			return fmt.Sprintf("host path %q exposes GOPOD control-plane storage", src)
		}
	}
	for _, sub := range []string{"/.local/share/gopod", "/.config/containers/systemd", "/.config/gopod"} {
		for _, candidate := range []string{clean, abs} {
			if candidate == "" {
				continue
			}
			if strings.HasSuffix(candidate, sub) || strings.Contains(candidate, sub+"/") {
				return fmt.Sprintf("host path %q exposes a GOPOD control-plane directory", src)
			}
		}
	}
	return ""
}

// ValidateRunVolumeSpec validates a raw podman volume spec of the form
// "source:target[:options]" (the shape compose files, Quadlet fallbacks and
// RunContainerOptions use). Only the source segment is security-relevant:
// the container target is inside the container namespace and the third
// segment carries podman mount options.
func ValidateRunVolumeSpec(spec string) error {
	if strings.ContainsAny(spec, "\x00\n\r") {
		return errors.New("volume spec contains control characters")
	}
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return errors.New("volume spec is empty")
	}
	// Podman volume specs follow source:target[:options] (2 or 3 parts).
	// Exactly 1 or 2 colons are allowed.
	parts := strings.Split(spec, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return fmt.Errorf("volume spec %q has invalid format (expected source:target[:options])", spec)
	}
	source := strings.TrimSpace(parts[0])
	target := strings.TrimSpace(parts[1])
	if source == "" || target == "" {
		return fmt.Errorf("volume spec %q must specify both source and target", spec)
	}
	if !strings.HasPrefix(target, "/") {
		return fmt.Errorf("volume spec %q target must be an absolute path", spec)
	}
	if len(parts) == 3 {
		opts := strings.TrimSpace(parts[2])
		if opts == "" {
			return fmt.Errorf("volume spec %q has empty options segment", spec)
		}
		if strings.ContainsAny(opts, `/\`) {
			return fmt.Errorf("volume spec %q options segment contains invalid characters", spec)
		}
	}
	return ValidateVolumeSource(source)
}
