package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/ijon6k/gopod/internal/podman"
)

// quadletIdentPattern accepts the base of a systemd unit name: alphanumeric
// first character, then alphanumerics, dots, dashes and underscores, 64
// characters max. A dash-leading value would be parsed as a CLI flag by
// systemctl/podman, so it is rejected before any command is built.
var quadletIdentPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

// QuadletUnit represents a systemd Quadlet declarative file and its live status.
type QuadletUnit struct {
	Name     string `json:"name"`     // e.g. "nginx.container"
	UnitName string `json:"unitName"` // e.g. "nginx.service"
	Type     string `json:"type"`     // "container", "pod", "volume", "network", "kube"
	Path     string `json:"path"`     // full file path on disk
	Status   string `json:"status"`   // "active", "inactive", "failed", "unmanaged"
	Content  string `json:"content"`  // raw unit configuration
}

func systemdServiceUnitName(fileOrName, base string) string {
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(fileOrName)), ".pod") {
		return fmt.Sprintf("%s-pod.service", base)
	}
	return fmt.Sprintf("%s.service", base)
}

func runtimeUserBusPath() string {
	if p := strings.TrimSpace(os.Getenv("GOPOD_USER_BUS")); p != "" {
		return p
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" {
		return filepath.Join(xdg, "bus")
	}
	return fmt.Sprintf("/run/user/%d/bus", os.Getuid())
}

func runtimeBusReachable() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = ctx
	conn, err := dbus.Connect(fmt.Sprintf("unix:path=%s", runtimeUserBusPath()))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func runtimeBusCall(ctx context.Context, method string, args ...interface{}) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := dbus.Connect(fmt.Sprintf("unix:path=%s", runtimeUserBusPath()))
	if err != nil {
		return err
	}
	defer conn.Close()
	obj := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1")
	return obj.CallWithContext(ctx, "org.freedesktop.systemd1.Manager."+method, 0, args...).Err
}

func runtimeBusUnitStatus(ctx context.Context, unit string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := dbus.Connect(fmt.Sprintf("unix:path=%s", runtimeUserBusPath()))
	if err != nil {
		return ""
	}
	defer conn.Close()
	obj := conn.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1")
	var unitPath dbus.ObjectPath
	if err := obj.CallWithContext(ctx, "org.freedesktop.systemd1.Manager.GetUnit", 0, unit).Store(&unitPath); err != nil || unitPath == "" {
		return "inactive"
	}
	uObj := conn.Object("org.freedesktop.systemd1", unitPath)
	prop, err := uObj.GetProperty("org.freedesktop.systemd1.Unit.ActiveState")
	if err != nil {
		return "inactive"
	}
	state, _ := prop.Value().(string)
	switch state {
	case "active":
		return "active"
	case "failed", "activating":
		return state
	default:
		return "inactive"
	}
}

// quadletSearchDirs returns directories scanned for Quadlet files.
func quadletSearchDirs() []string {
	var dirs []string
	if envDir := os.Getenv("QUADLET_DIR"); envDir != "" {
		dirs = append(dirs, envDir)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".config", "containers", "systemd"))
	}
	dirs = append(dirs, "/etc/containers/systemd")
	dirs = append(dirs, "./data/quadlets")
	return dirs
}

// ListQuadlets scans systemd quadlet search paths and returns active status.
func (s *Service) ListQuadlets(ctx context.Context) ([]QuadletUnit, error) {
	hasUserBus := runtimeBusReachable()
	hasSystemctl := false
	if !hasUserBus {
		if _, err := exec.LookPath("systemctl"); err == nil {
			hasSystemctl = true
		}
	}

	seen := make(map[string]bool)
	var units []QuadletUnit
	secretKeys := s.secretEnvKeys()

	// Fetch the container/pod lists once (only when the systemd fallback is needed).
	var podmanContainers []podman.ContainerItem
	var podmanPods []podman.PodItem
	if !hasSystemctl && !hasUserBus && s.client != nil {
		podmanContainers, _ = s.client.GetContainers(ctx)
		podmanPods, _ = s.client.GetPods(ctx)
	}

	for _, dir := range quadletSearchDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}

			fileName := entry.Name()
			ext := filepath.Ext(fileName)
			var unitType string
			switch strings.ToLower(ext) {
			case ".container":
				unitType = "container"
			case ".pod":
				unitType = "pod"
			case ".volume":
				unitType = "volume"
			case ".network":
				unitType = "network"
			case ".kube":
				unitType = "kube"
			default:
				continue
			}

			if seen[fileName] {
				continue
			}
			seen[fileName] = true

			fullPath := filepath.Join(dir, fileName)
			baseName := strings.TrimSuffix(fileName, ext)
			serviceUnit := systemdServiceUnitName(fileName, baseName)

			contentBytes, _ := os.ReadFile(fullPath)
			content := maskEnvironmentValues(string(contentBytes), secretKeys)

			status := "unmanaged"
			if hasSystemctl {
				cmd := exec.CommandContext(ctx, "systemctl", "--user", "is-active", serviceUnit)
				out, err := cmd.CombinedOutput()
				st := strings.TrimSpace(string(out))
				if err == nil && st == "active" {
					status = "active"
				} else if st == "failed" {
					status = "failed"
				} else if st == "activating" {
					status = "activating"
				} else {
					status = "inactive"
				}
			} else if hasUserBus {
				if st := runtimeBusUnitStatus(ctx, serviceUnit); st != "" {
					status = st
				}
			} else if unitType == "pod" && podmanPods != nil {
				for _, p := range podmanPods {
					if p.Name == baseName || p.Name == "pod_"+baseName {
						if strings.EqualFold(p.Status, "running") {
							status = "active"
						} else {
							status = "inactive"
						}
						break
					}
				}
			} else if podmanContainers != nil {
				// Fallback: consult the cached container list (fetched once
				// above). Pulling the full libpod container list inside this
				// per-file loop was an N+1: one HTTP round-trip + JSON decode
				// per unit file, per request.
				for _, c := range podmanContainers {
					for _, name := range c.Names {
						trimmed := strings.TrimPrefix(name, "/")
						if trimmed == baseName || trimmed == fmt.Sprintf("systemd-%s", baseName) {
							if strings.ToLower(c.State) == "running" {
								status = "active"
							} else {
								status = "inactive"
							}
							break
						}
					}
					if status != "unmanaged" {
						break
					}
				}
			}

			units = append(units, QuadletUnit{
				Name:     fileName,
				UnitName: serviceUnit,
				Type:     unitType,
				Path:     fullPath,
				Status:   status,
				Content:  content,
			})
		}
	}

	return units, nil
}

// GetQuadletContent reads a quadlet unit by file name.
func (s *Service) GetQuadletContent(name string) (string, error) {
	name = filepath.Base(name)
	for _, dir := range quadletSearchDirs() {
		p := filepath.Join(dir, name)
		if data, err := os.ReadFile(p); err == nil {
			return maskEnvironmentValues(string(data), s.secretEnvKeys()), nil
		}
	}
	return "", fmt.Errorf("quadlet unit file not found: %s", name)
}

// validateQuadletName derives and allowlists the unit base identifier used
// in systemctl/podman invocations. A dash-leading base (e.g. "--all.container"
// stripping to "--all") would otherwise land in flag position of
// `systemctl start` or `podman rm -f --all`, so every lifecycle verb funnels
// through this gate.
func validateQuadletName(name string) (string, error) {
	clean := strings.TrimSpace(name)
	if clean == "" || strings.Contains(clean, "..") {
		return "", fmt.Errorf("invalid quadlet identifier %q: must be an alphanumeric unit name", name)
	}
	if filepath.Base(clean) != clean {
		parent := filepath.Clean(filepath.Dir(clean))
		allowed := false
		for _, dir := range quadletSearchDirs() {
			if filepath.Clean(dir) == parent {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", fmt.Errorf("invalid quadlet identifier %q: path outside quadlet directories", name)
		}
	}
	base := strings.TrimSuffix(filepath.Base(clean), filepath.Ext(clean))
	if !quadletIdentPattern.MatchString(base) {
		return "", fmt.Errorf("invalid quadlet identifier %q: must be an alphanumeric unit name", name)
	}
	return base, nil
}

// StartQuadlet starts a quadlet unit via systemctl, D-Bus user bus, or podman.
func (s *Service) StartQuadlet(ctx context.Context, name string) error {
	base, err := validateQuadletName(name)
	if err != nil {
		return err
	}
	serviceUnit := systemdServiceUnitName(name, base)

	if runtimeBusReachable() {
		return runtimeBusCall(ctx, "StartUnit", serviceUnit, "replace")
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		cmd := exec.CommandContext(ctx, "systemctl", "--user", "start", serviceUnit)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl start error: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		return nil
	}

	if s.client != nil {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(name)), ".pod") {
			if err := s.client.StartPod(ctx, base); err == nil {
				return nil
			}
			return s.client.StartPod(ctx, "pod_"+base)
		}
		return s.client.StartContainer(ctx, base)
	}
	return fmt.Errorf("systemctl not available on host to control %s", serviceUnit)
}

// StopQuadlet stops a quadlet unit via systemctl, D-Bus user bus, and podman.
func (s *Service) StopQuadlet(ctx context.Context, name string) error {
	base, err := validateQuadletName(name)
	if err != nil {
		return err
	}
	serviceUnit := systemdServiceUnitName(name, base)

	var stopErr error
	if runtimeBusReachable() {
		stopErr = runtimeBusCall(ctx, "StopUnit", serviceUnit, "replace")
	} else if _, err := exec.LookPath("systemctl"); err == nil {
		cmd := exec.CommandContext(ctx, "systemctl", "--user", "stop", serviceUnit)
		if out, err := cmd.CombinedOutput(); err != nil {
			stopErr = fmt.Errorf("systemctl stop error: %s (%w)", strings.TrimSpace(string(out)), err)
		}
	}

	if s.client != nil {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(name)), ".pod") {
			_ = s.client.StopPod(ctx, base)
			_ = s.client.StopPod(ctx, "pod_"+base)
		} else {
			_ = s.client.StopContainer(ctx, base)
			_ = s.client.StopContainer(ctx, fmt.Sprintf("systemd-%s", base))
		}
	}

	return stopErr
}

// RestartQuadlet restarts a quadlet unit via systemctl, D-Bus user bus, or podman.
func (s *Service) RestartQuadlet(ctx context.Context, name string) error {
	base, err := validateQuadletName(name)
	if err != nil {
		return err
	}
	serviceUnit := systemdServiceUnitName(name, base)

	if runtimeBusReachable() {
		return runtimeBusCall(ctx, "RestartUnit", serviceUnit, "replace")
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		cmd := exec.CommandContext(ctx, "systemctl", "--user", "restart", serviceUnit)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl restart error: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		return nil
	}

	if s.client != nil {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(name)), ".pod") {
			if err := s.client.RestartPod(ctx, base); err == nil {
				return nil
			}
			return s.client.RestartPod(ctx, "pod_"+base)
		}
		_ = s.client.StopContainer(ctx, base)
		return s.client.StartContainer(ctx, base)
	}
	return fmt.Errorf("systemctl not available on host to control %s", serviceUnit)
}

// ReloadQuadlets executes systemctl --user daemon-reload (or D-Bus Reload).
func (s *Service) ReloadQuadlets(ctx context.Context) error {
	if runtimeBusReachable() {
		return runtimeBusCall(ctx, "Reload")
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		cmd := exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("daemon-reload error: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		return nil
	}
	return fmt.Errorf("systemctl not available (containerized runtime: unit files are mounted to host ~/.config/containers/systemd/)")
}

// DeleteQuadlet thoroughly stops systemd supervision, removes unit files, reloads daemon, and forces Podman container/pod removal.
func (s *Service) DeleteQuadlet(ctx context.Context, name string) error {
	// The derived identifier is interpolated into systemctl/podman invocations
	// below. A name like "--all.container" would otherwise strip to "--all"
	// and turn `podman rm -f --all` into a host-wide cleanup. Only honest
	// unit identifiers are accepted.
	base, err := validateQuadletName(name)
	if err != nil {
		return err
	}
	cleanName := filepath.Base(strings.TrimSpace(name))
	serviceUnit := fmt.Sprintf("%s.service", base)
	podUnit := fmt.Sprintf("%s-pod.service", base)

	// 1. Force Stop and Reset Systemd units while files are still on disk
	hasBus := runtimeBusReachable()
	if hasBus {
		_ = runtimeBusCall(ctx, "StopUnit", serviceUnit, "replace")
		_ = runtimeBusCall(ctx, "StopUnit", podUnit, "replace")
	} else if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.CommandContext(ctx, "systemctl", "--user", "stop", serviceUnit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "stop", podUnit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "kill", "--kill-who=all", "--signal=SIGKILL", serviceUnit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "kill", "--kill-who=all", "--signal=SIGKILL", podUnit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", serviceUnit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", podUnit).Run()
	}

	// 2. Remove all matching unit files across search dirs
	for _, dir := range quadletSearchDirs() {
		_ = os.Remove(filepath.Join(dir, cleanName))
		_ = os.Remove(filepath.Join(dir, fmt.Sprintf("%s.container", base)))
		_ = os.Remove(filepath.Join(dir, fmt.Sprintf("%s.pod", base)))
		_ = os.Remove(filepath.Join(dir, fmt.Sprintf("%s.volume", base)))
		_ = os.Remove(filepath.Join(dir, fmt.Sprintf("%s.network", base)))
	}

	// 3. Daemon reload and clean reset
	if hasBus {
		_ = runtimeBusCall(ctx, "Reload")
	} else if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload").Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", serviceUnit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", podUnit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed").Run()
	}

	// 4. Force remove container and pod in Podman
	if s.client != nil {
		_ = s.client.StopContainer(ctx, base)
		_ = s.client.DeleteContainer(ctx, base, true)
		_ = s.client.DeletePod(ctx, base, true)
	}
	rmCmd := exec.CommandContext(ctx, "podman", "rm", "-f", "--", base)
	rmPodCmd := exec.CommandContext(ctx, "podman", "pod", "rm", "-f", "--", base)
	if s.client != nil {
		s.client.SetupCmdEnv(rmCmd)
		s.client.SetupCmdEnv(rmPodCmd)
	}
	_ = rmCmd.Run()
	_ = rmPodCmd.Run()

	return nil
}
