package quadlet

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultUserDir returns the standard rootless Quadlet systemd unit directory
// (~/.config/containers/systemd), or an empty string if the home directory
// cannot be determined.
func DefaultUserDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		return ""
	}
	return filepath.Join(homeDir, ".config", "containers", "systemd")
}

// Dir returns the active systemd Quadlet unit directory inside the current
// process (QUADLET_DIR if set, otherwise ~/.config/containers/systemd).
func Dir() string {
	if envDir := strings.TrimSpace(os.Getenv("QUADLET_DIR")); envDir != "" {
		return envDir
	}
	return DefaultUserDir()
}

// ResolveDirs returns (systemdDirInContainer, hostQuadletDir) where
// hostQuadletDir is the path visible to the host's systemd user manager (used
// inside EnvironmentFile= directives).
func ResolveDirs() (systemdDir, hostDir string) {
	systemdDir = Dir()
	hostDir = strings.TrimSpace(os.Getenv("QUADLET_HOST_DIR"))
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

// HostDir returns the host-visible Quadlet directory path.
func HostDir() string {
	_, hostDir := ResolveDirs()
	return hostDir
}

// EnvFilePath returns the host-visible EnvironmentFile= path for a unit stem.
func EnvFilePath(unitStem string) string {
	hostDir := HostDir()
	if hostDir == "" || unitStem == "" {
		return ""
	}
	return filepath.Join(hostDir, fmt.Sprintf("%s.env", unitStem))
}
