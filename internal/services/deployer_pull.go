package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ijon6k/gopod/internal/credentials"
)

// resolveRegistry returns the configured registry credentials for a service
// (nil when the service has none, the entry has no username, or lookup fails).
func (d *Deployer) resolveRegistry(ctx context.Context, s Service) *credentials.ContainerRegistry {
	if s.RegistryID == "" || d.registryProvider == nil {
		return nil
	}
	reg, err := d.registryProvider.GetRegistry(ctx, s.RegistryID)
	if err != nil || reg == nil || reg.Username == "" || reg.Token == "" {
		return nil
	}
	return reg
}

// registryHost reduces a registry URL to the host used as the auth-file key
// ("https://ghcr.io/team/" -> "ghcr.io").
func registryHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	}
	raw = strings.TrimSuffix(raw, "/")
	if i := strings.Index(raw, "/"); i >= 0 {
		raw = raw[:i]
	}
	if raw == "" {
		return "docker.io"
	}
	return raw
}

// writeRegistriesAuthFile builds a temporary 0600 Podman auth file for the
// service's selected registry (or, for multi-image compose stacks without an
// explicit RegistryID, every configured registry whose host appears in
// composeYAML). It returns the file path, the matched registry hosts, and a
// cleanup callback.
func (d *Deployer) writeRegistriesAuthFile(ctx context.Context, s Service, composeYAML string) (string, []string, func(), error) {
	noop := func() {}
	if d.registryProvider == nil {
		return "", nil, noop, nil
	}

	var regs []*credentials.ContainerRegistry
	if reg := d.resolveRegistry(ctx, s); reg != nil {
		regs = append(regs, reg)
	} else if composeYAML != "" {
		if lister, ok := d.registryProvider.(interface {
			ListRegistries(context.Context) ([]credentials.ContainerRegistry, error)
		}); ok {
			if list, err := lister.ListRegistries(ctx); err == nil {
				lowerYAML := strings.ToLower(composeYAML)
				for _, item := range list {
					host := strings.ToLower(registryHost(item.URL))
					if host == "" || !strings.Contains(lowerYAML, host) {
						continue
					}
					if full, err := d.registryProvider.GetRegistry(ctx, item.ID); err == nil && full != nil && full.Username != "" && full.Token != "" {
						regs = append(regs, full)
					}
				}
			}
		}
	}

	if len(regs) == 0 {
		return "", nil, noop, nil
	}

	auths := make(map[string]any, len(regs))
	var hosts []string
	seen := make(map[string]bool, len(regs))
	for _, reg := range regs {
		host := registryHost(reg.URL)
		auth := base64.StdEncoding.EncodeToString([]byte(reg.Username + ":" + reg.Token))
		auths[host] = map[string]string{"auth": auth}
		if !seen[host] {
			seen[host] = true
			hosts = append(hosts, host)
		}
	}

	raw, err := json.Marshal(map[string]any{"auths": auths})
	if err != nil {
		return "", nil, noop, fmt.Errorf("encode auth file: %w", err)
	}

	base := d.dataDir
	if base == "" {
		base = os.TempDir()
	}
	authDir := filepath.Join(base, "auth")
	if err := os.MkdirAll(authDir, 0700); err != nil {
		return "", nil, noop, fmt.Errorf("create auth dir: %w", err)
	}
	f, err := os.CreateTemp(authDir, "registry-*.json")
	if err != nil {
		return "", nil, noop, fmt.Errorf("create auth file: %w", err)
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }

	if err := f.Chmod(0600); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, noop, fmt.Errorf("chmod auth file: %w", err)
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, noop, fmt.Errorf("write auth file: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, noop, fmt.Errorf("close auth file: %w", err)
	}
	return path, hosts, cleanup, nil
}

// writeRegistryAuthFile writes a temporary podman auth file for the registry
// and returns its path plus a cleanup func. The file is mode 0600 and lives in
// the data directory so the credentials used for a pull never appear in the
// process argv (visible to any local user via `ps`).
func (d *Deployer) writeRegistryAuthFile(reg *credentials.ContainerRegistry) (string, func(), error) {
	auth := base64.StdEncoding.EncodeToString([]byte(reg.Username + ":" + reg.Token))
	payload := map[string]any{
		"auths": map[string]any{
			registryHost(reg.URL): map[string]string{"auth": auth},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", func() {}, fmt.Errorf("encode auth file: %w", err)
	}

	base := d.dataDir
	if base == "" {
		base = os.TempDir()
	}
	authDir := filepath.Join(base, "auth")
	if err := os.MkdirAll(authDir, 0700); err != nil {
		return "", func() {}, fmt.Errorf("create auth dir: %w", err)
	}
	f, err := os.CreateTemp(authDir, "registry-*.json")
	if err != nil {
		return "", func() {}, fmt.Errorf("create auth file: %w", err)
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }

	if err := f.Chmod(0600); err != nil {
		f.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("chmod auth file: %w", err)
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("write auth file: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("close auth file: %w", err)
	}
	return path, cleanup, nil
}

// pullImage runs `podman pull <image>`, authenticating through a temporary
// auth file when registry credentials are configured. Returns the pull error;
// callers that can fall back to a locally cached image may ignore it.
func (d *Deployer) pullImage(ctx context.Context, image string, reg *credentials.ContainerRegistry, logLine func(string)) error {
	args := []string{"pull"}
	cleanup := func() {}
	if reg != nil {
		authFile, done, err := d.writeRegistryAuthFile(reg)
		if err != nil {
			if logLine != nil {
				logLine(fmt.Sprintf("[WARN] Could not prepare registry auth file: %v", err))
			}
		} else {
			args = append(args, "--authfile", authFile)
			cleanup = done
		}
	}
	defer cleanup()
	args = append(args, image)

	if logLine != nil {
		logLine(fmt.Sprintf("[STEP] Initiating stream pull for image: %s", image))
	}

	fullArgs := append([]string{"--log-level=info"}, args...)
	pullCmd := exec.CommandContext(ctx, "podman", fullArgs...)
	d.setupCmdEnv(pullCmd)
	// Force colored/progress terminal output to enable Podman download progress bars
	pullCmd.Env = append(pullCmd.Env, "TERM=vt100")
	pStdout, _ := pullCmd.StdoutPipe()
	pStderr, _ := pullCmd.StderrPipe()
	if err := pullCmd.Start(); err != nil {
		if logLine != nil {
			logLine(fmt.Sprintf("[ERROR] Failed to spawn podman pull: %v", err))
		}
		return err
	}
	d.streamPipes(pStdout, pStderr, func(line string) {
		if logLine == nil {
			return
		}
		clean := strings.TrimSpace(line)
		if clean == "" {
			return
		}
		// Strip ANSI escape codes if present so log viewer renders clean progress
		if strings.Contains(clean, "\x1b[") {
			var b strings.Builder
			inEsc := false
			for i := 0; i < len(clean); i++ {
				if clean[i] == 0x1b {
					inEsc = true
					continue
				}
				if inEsc {
					if (clean[i] >= 'A' && clean[i] <= 'Z') || (clean[i] >= 'a' && clean[i] <= 'z') {
						inEsc = false
					}
					continue
				}
				b.WriteByte(clean[i])
			}
			clean = strings.TrimSpace(b.String())
		}
		if clean != "" {
			// Prefix download layer progress with icon if relevant
			if strings.Contains(clean, "Downloading") || strings.Contains(clean, "Extracting") || strings.Contains(clean, "Copying blob") || strings.Contains(clean, "Writing manifest") {
				logLine("[STEP] " + clean)
			} else {
				logLine(clean)
			}
		}
	})
	err := pullCmd.Wait()
	if err != nil {
		if logLine != nil {
			logLine(fmt.Sprintf("[WARN] Podman pull finished with notice/error: %v", err))
		}
	} else if logLine != nil {
		logLine(fmt.Sprintf("[OK] Successfully pulled image '%s'", image))
	}
	return err
}
