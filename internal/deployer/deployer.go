package deployer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ijon6k/gopod/internal/credentials"
	"github.com/ijon6k/gopod/internal/podman"
)

// SSHKeyProvider provides private SSH keys for Git authentication.
type SSHKeyProvider interface {
	GetPrivateKey(ctx context.Context, id string) (string, error)
}

// GitTokenProvider provides HTTPS access tokens for Git authentication.
type GitTokenProvider interface {
	GetGitToken(ctx context.Context, id string) (*credentials.GitToken, error)
}

// GitHubAppTokenProvider mints short-lived installation tokens for GitHub App clones.
type GitHubAppTokenProvider interface {
	GetCloneToken(ctx context.Context, appID string) (string, error)
}

// RegistryProvider provides credentials for private container registries.
type RegistryProvider interface {
	GetRegistry(ctx context.Context, id string) (*credentials.ContainerRegistry, error)
}

// DeployResult holds metadata about a completed deployment.
type DeployResult struct {
	ContainerName     string
	CommitHash        string
	CommitMessage     string
	Image             string
	Version           string
	PodRecreated      bool
	SyncedComposeYaml string
}

// Deployer manages container lifecycle, rolling updates, compose stacks, and source builds.
type Deployer struct {
	podmanClient           *podman.Client
	sshKeyProvider         SSHKeyProvider
	gitTokenProvider       GitTokenProvider
	githubAppTokenProvider GitHubAppTokenProvider
	registryProvider       RegistryProvider
	logManager             *LogManager
	dataDir                string
	repo                   Repository
	buildkitMu             sync.Mutex

	// Optional overrides used in unit tests for readiness gating.
	readinessInspectFn    func(ctx context.Context, idOrName string) (*podman.ContainerInspectState, error)
	readinessTimeout      time.Duration
	readinessPollInterval time.Duration
	readinessGracePeriod  time.Duration
}

// NewDeployer creates a new container deployer.
func NewDeployer(client *podman.Client, keyProvider SSHKeyProvider, logMgr *LogManager, dataDir string) *Deployer {
	if dataDir == "" {
		dataDir = "./data"
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	_ = os.MkdirAll(dataDir, 0755)
	return &Deployer{
		podmanClient:   client,
		sshKeyProvider: keyProvider,
		logManager:     logMgr,
		dataDir:        dataDir,
	}
}

// SetRegistryProvider configures private registry credential resolution.
func (d *Deployer) SetRegistryProvider(rp RegistryProvider) {
	d.registryProvider = rp
}

// SetGitTokenProvider configures HTTPS Git credential resolution.
func (d *Deployer) SetGitTokenProvider(gp GitTokenProvider) {
	d.gitTokenProvider = gp
}

// SetGitHubAppTokenProvider configures GitHub App installation token resolution.
func (d *Deployer) SetGitHubAppTokenProvider(gp GitHubAppTokenProvider) {
	d.githubAppTokenProvider = gp
}

// SetServiceRepo configures the service repository for member introspection.
func (d *Deployer) SetServiceRepo(repo Repository) {
	d.repo = repo
}

// DataDir returns the deployer's root data directory.
func (d *Deployer) DataDir() string {
	return d.dataDir
}

// PodmanClient returns the configured Podman API client, or nil.
func (d *Deployer) PodmanClient() *podman.Client {
	return d.podmanClient
}

// LogManager returns the configured deployment log manager, or nil.
func (d *Deployer) LogManager() *LogManager {
	return d.logManager
}

// setupCmdEnv configures environment variables so that subprocesses (podman CLI, podman-compose) connect to the host Podman socket.
func (d *Deployer) setupCmdEnv(cmd *exec.Cmd) {
	socket := ""
	if d.podmanClient != nil {
		socket = d.podmanClient.SocketPath()
	}
	if socket == "" {
		socket = os.Getenv("PODMAN_SOCKET")
	}
	if socket == "" {
		socket = os.Getenv("CONTAINER_HOST")
	}
	if socket == "" {
		socket = "/run/podman/podman.sock"
	}
	socketClean := strings.TrimPrefix(socket, "unix://")
	socketURL := fmt.Sprintf("unix://%s", socketClean)

	existingEnv := os.Environ()
	var newEnv []string
	for _, e := range existingEnv {
		// Prevent internal control-plane environment variables from polluting workload subprocesses
		if strings.HasPrefix(e, "PORT=") ||
			strings.HasPrefix(e, "CADDY_ADMIN_URL=") ||
			strings.HasPrefix(e, "GOPOD_DB_PATH=") {
			continue
		}
		if !strings.HasPrefix(e, "CONTAINER_HOST=") &&
			!strings.HasPrefix(e, "DOCKER_HOST=") &&
			!strings.HasPrefix(e, "PODMAN_SOCKET=") {
			newEnv = append(newEnv, e)
		}
	}
	newEnv = append(newEnv,
		fmt.Sprintf("CONTAINER_HOST=%s", socketURL),
		fmt.Sprintf("DOCKER_HOST=%s", socketURL),
		fmt.Sprintf("PODMAN_SOCKET=%s", socketClean),
	)

	// Guarantee rootless systemd user session environment (XDG_RUNTIME_DIR and DBUS)
	uid := os.Getuid()
	userRunDir := fmt.Sprintf("/run/user/%d", uid)
	hasXDG := false
	for _, e := range newEnv {
		if strings.HasPrefix(e, "XDG_RUNTIME_DIR=") {
			hasXDG = true
			break
		}
	}
	if !hasXDG {
		if _, err := os.Stat(userRunDir); err == nil {
			newEnv = append(newEnv, fmt.Sprintf("XDG_RUNTIME_DIR=%s", userRunDir))
		}
	}

	hasDBUS := false
	for _, e := range newEnv {
		if strings.HasPrefix(e, "DBUS_SESSION_BUS_ADDRESS=") {
			hasDBUS = true
			break
		}
	}
	if !hasDBUS {
		busPath := filepath.Join(userRunDir, "bus")
		if _, err := os.Stat(busPath); err == nil {
			newEnv = append(newEnv, fmt.Sprintf("DBUS_SESSION_BUS_ADDRESS=unix:path=%s", busPath))
		}
	}

	// Ensure short-name resolution works in headless/non-interactive subprocesses
	// (e.g. pulling postgres:16-alpine or redis:7-alpine in podman-compose without TTY prompt error).
	hasRegistriesConf := false
	for _, e := range newEnv {
		if strings.HasPrefix(e, "CONTAINERS_REGISTRIES_CONF=") {
			hasRegistriesConf = true
			break
		}
	}
	if !hasRegistriesConf && d.dataDir != "" {
		registriesPath := filepath.Join(d.dataDir, "registries.conf")
		if _, err := os.Stat(registriesPath); os.IsNotExist(err) {
			content := "unqualified-search-registries = [\"docker.io\", \"quay.io\"]\nshort-name-mode = \"permissive\"\n"
			_ = os.WriteFile(registriesPath, []byte(content), 0644)
		}
		if _, err := os.Stat(registriesPath); err == nil {
			newEnv = append(newEnv, fmt.Sprintf("CONTAINERS_REGISTRIES_CONF=%s", registriesPath))
		}
	}

	cmd.Env = newEnv
}

// GenerateContainerName creates a collision-resistant name: <project>-<service>-<shortHash>
func GenerateContainerName(projectID, serviceName string) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	hash := hex.EncodeToString(b)

	cleanProject := strings.ToLower(strings.ReplaceAll(projectID, " ", "-"))
	cleanService := strings.ToLower(strings.ReplaceAll(serviceName, " ", "-"))

	return fmt.Sprintf("%s-%s-%s", cleanProject, cleanService, hash)
}

// DeployService executes a deployment according to the service workload type and writes logs.
func (d *Deployer) DeployService(ctx context.Context, s Service, depID string, trigger ...string) (*DeployResult, error) {
	// Never start a workload with an empty env list when the stored list is
	// merely unreadable: that would silently drop authentication secrets and
	// database credentials from the running container.
	if s.EnvDecryptionError {
		return nil, errors.New("stored environment variables cannot be decrypted with the current master key; re-enter them before deploying")
	}
	trig := "manual"
	if len(trigger) > 0 && trigger[0] != "" {
		trig = trigger[0]
	}

	defer func() {
		if d.logManager != nil {
			d.logManager.CloseLog(depID)
		}
	}()

	logLine := func(line string) {
		if d.logManager != nil {
			d.logManager.LogLine(depID, line)
		}
		log.Printf("[%s] %s", s.Name, line)
	}

	logLine(fmt.Sprintf("[STEP] Starting deployment for service '%s' (type: %s, trigger: %s)", s.Name, s.Type, trig))

	if trig == "fresh_volumes" || trig == "fresh" {
		logLine("[STEP] Fresh volumes requested: purging existing service volumes before deployment...")
		d.PurgeServiceVolumes(ctx, s, logLine)
	}

	// ── 1. QUADLET WORKLOAD (Promoted services keep SourceType, so check Quadlet first) ──
	// Un-promoted pods (Type == "pod") persist a Quadlet recovery bundle on disk
	// without switching runtime to Quadlet, so keep Type == "pod" routed to deployPod.
	if s.Type == "quadlet" || s.RuntimeTarget == "quadlet" ||
		(s.Type != "pod" && s.Type != "compose" && s.Type != "kubernetes" && s.Type != "k8s" && strings.TrimSpace(s.QuadletConfig) != "") {
		return d.deployQuadlet(ctx, s, depID, trig, logLine)
	}

	// ── 2. POD WORKLOAD (Must precede k8s/compose to prevent interception) ──
	if s.Type == "pod" || s.SourceType == "pod" ||
		(s.RuntimeTarget == "pod" && s.Image == "" && s.GitRepo == "" && !isGitSource(s) && s.SourceType != "drop" && s.Type != "static") {
		return d.deployPod(ctx, s, depID, logLine)
	}

	// ── 3. KUBERNETES MANIFEST WORKLOAD ──
	if (s.Type == "kubernetes" || s.Type == "k8s" || strings.TrimSpace(s.K8sYaml) != "") && s.Type != "pod" && s.SourceType != "pod" && s.Type != "compose" && s.Type != "quadlet" && s.RuntimeTarget != "quadlet" {
		return d.deployKube(ctx, s, depID, trig, logLine)
	}

	// ── 4. COMPOSE WORKLOAD ──
	if (s.Type == "compose" || strings.TrimSpace(s.ComposeYaml) != "") && s.Type != "pod" && s.SourceType != "pod" && s.Type != "quadlet" && s.RuntimeTarget != "quadlet" {
		return d.deployCompose(ctx, s, depID, trig, logLine)
	}

	// ── 5. STATIC DROP WORKLOAD ──
	if s.SourceType == "drop" || s.Type == "static" {
		return d.deployDrop(ctx, s, depID, trig, logLine)
	}

	// ── 6. GIT WORKLOAD ──
	if isGitSource(s) {
		return d.deployGit(ctx, s, depID, trig, logLine)
	}

	// ── 7. DIRECT IMAGE WORKLOAD ──
	return d.deployImage(ctx, s, depID, trig, logLine)
}

// isGitSource distinguishes a clone URL from an image name or static path.
// The UI stores the clone URL in Source, so both Source and the legacy GitRepo
// field must be recognized.
func isGitSource(s Service) bool {
	source := strings.TrimSpace(s.Source)
	return strings.TrimSpace(s.GitRepo) != "" || source == "git" ||
		strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") ||
		strings.HasPrefix(source, "ssh://") || strings.HasPrefix(source, "git://") ||
		strings.HasPrefix(source, "git@") || strings.HasSuffix(source, ".git")
}

func (d *Deployer) streamPipes(stdout, stderr io.Reader, logLine func(string)) []string {
	var errLines []string
	var mu sync.Mutex
	done := make(chan bool, 2)
	stream := func(r io.Reader, isErr bool) {
		if r == nil {
			done <- true
			return
		}
		err := streamLines(r, func(text string) {
			logLine(text)
			lower := strings.ToLower(text)
			if isErr || strings.HasPrefix(text, "Error:") ||
				strings.Contains(lower, "requested access to the resource is denied") ||
				strings.Contains(lower, "cannot be used as a dependency") ||
				strings.Contains(lower, "no such container") ||
				strings.Contains(lower, "failed to start") {
				if !strings.Contains(lower, "warning") && !strings.Contains(lower, "resolving") {
					mu.Lock()
					errLines = append(errLines, text)
					mu.Unlock()
				}
			}
		})
		if err != nil && !errors.Is(err, io.EOF) {
			logLine("[stream error] " + err.Error())
		}
		// Drain unconditionally: if the record loop ever stops early (an
		// unexpected reader error), a child blocked on stdout/stderr write()
		// must not wedge the entire deploy until the context deadline.
		_, _ = io.Copy(io.Discard, r)
		done <- true
	}
	go stream(stdout, false)
	go stream(stderr, true)
	<-done
	<-done
	return errLines
}
