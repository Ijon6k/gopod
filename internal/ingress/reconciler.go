package ingress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ijon6k/gopod/internal/compose"
)

// ServiceMeta provides workload metadata needed for ingress upstream resolution.
type ServiceMeta struct {
	ID        string
	Name      string
	Type      string
	InPod     bool
	PodID     string
	ProjectID string
}

// ServiceResolver queries service metadata by service ID or name.
type ServiceResolver func(ctx context.Context, idOrName string) (*ServiceMeta, error)

// Reconciler synchronizes database domain routes into Caddy reverse proxy.
type Reconciler struct {
	adminURL string
	// configuredAdminURL is the admin endpoint as provided by configuration. At
	// runtime adminURL may switch to a fallback endpoint; bind decisions in the
	// generated Caddyfile must stay based on the configured value.
	configuredAdminURL string
	caddyfilePath      string
	logFilePath        string
	controlPort        string
	httpPort           int
	httpsPort          int
	httpClient         *http.Client
	// reconcileMu serializes full reconciles. Every domain mutation spawns an
	// asyncReconcile goroutine; without serialization two interleaved runs can
	// write the same Caddyfile path concurrently (torn file) and race the
	// admin reload (last-writer-wins with a stale snapshot).
	reconcileMu     sync.Mutex
	mu              sync.RWMutex
	hostDomainMap   map[string]Domain
	serviceResolver ServiceResolver
	panelSettings   PanelSettings
	customCaddyfile string
}

// AccessLogItem represents a structured Caddy JSON access log.
type AccessLogItem struct {
	ID          string  `json:"id"`
	Timestamp   string  `json:"timestamp"`
	TimeAgo     string  `json:"timeAgo"`
	ClientIP    string  `json:"clientIp"`
	Method      string  `json:"method"`
	Host        string  `json:"host"`
	URI         string  `json:"uri"`
	Status      int     `json:"status"`
	DurationMs  float64 `json:"durationMs"`
	BytesSent   string  `json:"bytesSent"`
	Upstream    string  `json:"upstream"`
	ServiceID   string  `json:"serviceId,omitempty"`
	ProjectID   string  `json:"projectId,omitempty"`
	ServiceName string  `json:"serviceName,omitempty"`
}

// unixDialContextFunc builds an http.DialContext that dials a unix domain
// socket instead of TCP. It is used for CADDY_ADMIN_URL=unix://... so the
// admin API transport matches Caddy's "admin unix//path" bind.
func unixDialContextFunc(path string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		d := &net.Dialer{Timeout: 5 * time.Second}
		return d.DialContext(ctx, "unix", path)
	}
}

// NewReconciler creates a Caddy synchronizer.
func NewReconciler(adminURL, caddyfilePath string) *Reconciler {
	if adminURL == "" {
		adminURL = "http://127.0.0.1:2019"
	}
	if caddyfilePath == "" {
		if _, err := os.Stat("./caddy/Caddyfile"); err == nil {
			caddyfilePath = "./caddy/Caddyfile"
		} else if _, err := os.Stat("../caddy/Caddyfile"); err == nil {
			caddyfilePath = "../caddy/Caddyfile"
		} else {
			home, err := os.UserHomeDir()
			if err == nil {
				caddyfilePath = filepath.Join(home, ".config", "gopod", "caddy", "Caddyfile")
			} else {
				caddyfilePath = "Caddyfile"
			}
		}
	}

	logPath := os.Getenv("CADDY_LOG_PATH")
	if logPath == "" {
		if _, err := os.Stat("/var/log/caddy/access.log"); err == nil {
			logPath = "/var/log/caddy/access.log"
		} else if _, err := os.Stat("./caddy/logs/access.log"); err == nil {
			logPath = "./caddy/logs/access.log"
		} else if _, err := os.Stat("../caddy/logs/access.log"); err == nil {
			logPath = "../caddy/logs/access.log"
		} else if _, err := os.Stat("./caddy/logs"); err == nil {
			logPath = "./caddy/logs/access.log"
		} else if _, err := os.Stat("../caddy/logs"); err == nil {
			logPath = "../caddy/logs/access.log"
		} else {
			home, err := os.UserHomeDir()
			if err == nil {
				logPath = filepath.Join(home, ".local", "share", "gopod", "logs", "access.log")
			} else {
				logPath = "/var/log/caddy/access.log"
			}
		}
	}
	_ = os.MkdirAll(filepath.Dir(logPath), 0755)

	ctrlPort := os.Getenv("PORT")
	if ctrlPort == "" {
		ctrlPort = "8085"
	}

	return &Reconciler{
		adminURL:           adminURL,
		configuredAdminURL: adminURL,
		caddyfilePath:      caddyfilePath,
		logFilePath:        logPath,
		controlPort:        ctrlPort,
		httpClient:         newAdminHTTPClient(adminURL),
	}
}

// newAdminHTTPClient builds the HTTP client used for Caddy admin API calls.
// When the configured endpoint is a unix:// URL the client dials the socket
// (request URLs still use the "http://unix" pseudo-host scheme); otherwise a
// plain TCP client with a bounded timeout is returned.
func newAdminHTTPClient(adminURL string) *http.Client {
	if isAdminUDS(adminURL) {
		path := adminSocketPath(adminURL)
		if path == "" {
			return &http.Client{Timeout: 5 * time.Second}
		}
		return &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				DialContext:        unixDialContextFunc(path),
				MaxIdleConns:       2,
				IdleConnTimeout:    30 * time.Second,
				DisableCompression: true,
			},
		}
	}
	return &http.Client{Timeout: 5 * time.Second}
}

// SetControlPort sets the GOPOD dashboard/control plane port for reverse proxying.
func (r *Reconciler) SetControlPort(port string) {
	if port != "" {
		r.controlPort = port
	}
}

// SetServiceResolver sets the service metadata lookup function for intelligent Pod DNS routing.
func (r *Reconciler) SetServiceResolver(resolver ServiceResolver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.serviceResolver = resolver
}

func sanitizePodSlug(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	lower = strings.TrimPrefix(lower, "pod_")
	var b strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' || r == '/' || r == ':' {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func canonicalPodHost(raw string) string {
	slug := sanitizePodSlug(raw)
	if slug == "" {
		slug = "pod-service"
	}
	return fmt.Sprintf("pod_%s", slug)
}

// SetIngressPorts manually sets the public/dev HTTP and HTTPS ports.
func (r *Reconciler) SetIngressPorts(httpPort, httpsPort int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if httpPort > 0 {
		r.httpPort = httpPort
	}
	if httpsPort > 0 {
		r.httpsPort = httpsPort
	}
}

// GetIngressPorts returns the active HTTP and HTTPS host ports.
func (r *Reconciler) GetIngressPorts() (int, int) {
	r.mu.RLock()
	hp, hsp := r.httpPort, r.httpsPort
	r.mu.RUnlock()
	if hp > 0 && hsp > 0 {
		return hp, hsp
	}
	return detectCaddyPorts()
}

func detectCaddyPorts() (int, int) {
	httpPort := 80
	httpsPort := 443
	if env := os.Getenv("HTTP_PORT"); env != "" {
		if p, err := strconv.Atoi(env); err == nil && p > 0 {
			httpPort = p
		}
	}
	if env := os.Getenv("HTTPS_PORT"); env != "" {
		if p, err := strconv.Atoi(env); err == nil && p > 0 {
			httpsPort = p
		}
	}

	// In dev or rootless, inspect active caddy container ports via Podman CLI.
	// The CLI talks to a socket that can stall; a request-path call with no
	// deadline would hang the HTTP handler forever, so it is bounded.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "podman", "ps", "--filter", "name=caddy", "--format", "{{.Ports}}")
	if out, err := cmd.Output(); err == nil && len(out) > 0 {
		portsStr := string(out)
		for _, part := range strings.Split(portsStr, ",") {
			part = strings.TrimSpace(part)
			if strings.Contains(part, "->80/tcp") {
				if idx := strings.Index(part, "->"); idx != -1 {
					hostPart := part[:idx]
					if colon := strings.LastIndex(hostPart, ":"); colon != -1 {
						if p, err := strconv.Atoi(hostPart[colon+1:]); err == nil && p > 0 {
							httpPort = p
						}
					}
				}
			} else if strings.Contains(part, "->443/tcp") {
				if idx := strings.Index(part, "->"); idx != -1 {
					hostPart := part[:idx]
					if colon := strings.LastIndex(hostPart, ":"); colon != -1 {
						if p, err := strconv.Atoi(hostPart[colon+1:]); err == nil && p > 0 {
							httpsPort = p
						}
					}
				}
			}
		}
	}
	return httpPort, httpsPort
}

// Reconcile generates the Caddyfile and hot-reloads Caddy via Admin API.
// ErrCaddyNotApplied reports a reconcile where no running Caddy picked up the
// result: either no admin endpoint answered (the new Caddyfile was persisted
// for the next restart) or Caddy actively rejected the config (the previous
// on-disk Caddyfile stays in charge). Callers must surface this instead of
// reporting success: `reload.go`/reload endpoints previously returned HTTP 200
// "reloaded successfully" while nothing changed in Caddy.
var ErrCaddyNotApplied = errors.New("caddy reload not applied")

// ReconcileFunc fetches the latest domain list inside reconcileMu so concurrent
// mutations can never serialize out-of-order and resurrect deleted domains.
func (r *Reconciler) ReconcileFunc(ctx context.Context, fetch func(context.Context) ([]Domain, error)) error {
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()

	domains, err := fetch(ctx)
	if err != nil {
		return err
	}
	return r.reconcileLocked(ctx, domains)
}

func (r *Reconciler) Reconcile(ctx context.Context, domains []Domain) error {
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()
	return r.reconcileLocked(ctx, domains)
}

func (r *Reconciler) reconcileLocked(ctx context.Context, domains []Domain) error {

	r.mu.Lock()
	r.hostDomainMap = make(map[string]Domain, len(domains))
	for _, d := range domains {
		cleanHost := strings.ToLower(strings.TrimSpace(d.Hostname))
		if cleanHost != "" {
			r.hostDomainMap[cleanHost] = d
		}
	}
	r.mu.Unlock()

	content := r.GenerateCaddyfile(domains)

	// Verbose per-route mapping log: hostname -> upstream host:port + flags.
	validDomains := 0
	skippedDomains := 0
	for _, d := range domains {
		route, err := r.buildDomainRoute(d)
		if err != nil {
			skippedDomains++
			log.Printf("[WARN] Skipping invalid domain rule %q: %v", d.Hostname, err)
			continue
		}
		validDomains++
		targetUpstream := fmt.Sprintf("%s:%d", route.Upstream, d.ContainerPort)
		path := d.PathPrefix
		if path == "" {
			path = "/"
		}
		log.Printf("[ingress] route %s -> %s (tls=%v basicAuth=%v path=%s)", route.Hostname, targetUpstream, d.TLS, d.BasicAuth, path)
	}
	if skippedDomains > 0 {
		emitEngineEvent(ctx, "warn", "system", "", "", "engine", "ingress.domains_skipped",
			fmt.Sprintf("Ingress skipped %d invalid domain rule(s)", skippedDomains),
			map[string]any{"skipped": skippedDomains, "domains": len(domains)})
	}

	// 1. Hot-reload via the Caddy Admin API (/load with Caddyfile adapter),
	// with endpoint automatic fallback. An actively rejected config (HTTP 400+)
	// must never be persisted to disk: a broken Caddyfile would make Caddy
	// refuse to start at next boot. When no admin endpoint answers at all the
	// file is still written, so the config reaches Caddy on its next restart.
	//
	// Unix-socket endpoints never contribute TCP fallback candidates: the
	// socket is the whole transport, and its absence means Caddy is not
	// running at the configured path (a genuine not-applied condition) rather
	// than a bind-address mismatch to work around.
	//
	// adminRequestURL (definition below) maps a configured admin endpoint to
	// its request-usable URL: unix:// endpoints become the pseudo host
	// "http://unix" because the custom transport dials the socket path itself.
	r.mu.RLock()
	currentAdminURL := r.adminURL
	r.mu.RUnlock()
	endpoints := []string{adminRequestURL(currentAdminURL)}
	if !isAdminUDS(currentAdminURL) {
		if currentAdminURL == "http://caddy:2019" {
			endpoints = append(endpoints, "http://127.0.0.1:2019", "http://localhost:2019")
		} else if strings.Contains(currentAdminURL, "127.0.0.1") || strings.Contains(currentAdminURL, "localhost") {
			endpoints = append(endpoints, "http://caddy:2019")
		}
	}

	var lastErr error
	rejected := false
	reloaded := false
	unreachable := 0
	for _, endpoint := range endpoints {
		// A dead endpoint must not stall the whole fallback chain (or the
		// persistence below) for the httpClient's full default timeout: bound
		// every single /load attempt independently.
		attemptCtx, cancelAttempt := context.WithTimeout(ctx, 2*time.Second)
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, endpoint+"/load", bytes.NewBufferString(content))
		if err != nil {
			cancelAttempt()
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "text/caddyfile")

		resp, err := r.httpClient.Do(req)
		cancelAttempt()
		if err != nil {
			lastErr = err
			unreachable++
			continue
		}
		// Close explicitly per iteration instead of deferring inside the loop
		// (defer would hold every response body until the loop exits).
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		_ = resp.Body.Close()

		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("caddy API reload returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
			rejected = true
			continue
		}

		// Track the endpoint: for unix sockets, preserve the configured
		// URL instead of the synthetic "http://unix" request URL. For TCP,
		// keep the working fallback endpoint to avoid future retry timeouts.
		r.mu.Lock()
		if isAdminUDS(r.configuredAdminURL) {
			r.adminURL = r.configuredAdminURL
		} else {
			r.adminURL = endpoint
		}
		newAdminURL := r.adminURL
		r.mu.Unlock()
		log.Printf("[OK] Caddy ingress updated with %d domain rules via %s", validDomains, newAdminURL)
		reloaded = true
		rejected = false
		break
	}

	if rejected {
		log.Printf("[WARN] Caddy rejected the new configuration, keeping the previous on-disk Caddyfile: %v; in-memory config is unchanged", lastErr)
	} else {
		// 2. Persist to disk so the config survives restarts. The file holds
		// bcrypt password hashes — owner-only permissions (chmod re-tightens
		// files that predate the 0600 rule).
		dir := filepath.Dir(r.caddyfilePath)
		_ = os.MkdirAll(dir, 0700)
		if err := os.WriteFile(r.caddyfilePath, []byte(content), 0600); err != nil {
			log.Printf("[WARN] Failed to write Caddyfile to disk (%s): %v", r.caddyfilePath, err)
		} else {
			_ = os.Chmod(r.caddyfilePath, 0600)
		}
	}

	if !reloaded && lastErr != nil {
		if rejected {
			log.Printf("[INFO] Caddy Admin API not reachable on remaining endpoints after a rejected config; the previous Caddyfile at %s stays in charge.", r.caddyfilePath)
		} else {
			log.Printf("[INFO] Caddy Admin API not reachable on any endpoint (%d tried: %v). Caddyfile written to %s, applied at next restart.", unreachable, lastErr, r.caddyfilePath)
		}
	}
	emitIngressReconcileEvent(ctx, validDomains, reloaded)
	if reloaded {
		return nil
	}
	// An admin endpoint either never answered or actively rejected the input:
	// the operator must see a failure, not a green 200 (until now endpoints
	// returned "reloaded successfully" in both cases).
	kind := "no admin endpoint answered"
	if rejected {
		kind = "config rejected by Caddy"
	}
	return fmt.Errorf("ingress %s (Caddyfile at %s stays authoritative): %w: %w",
		kind, r.caddyfilePath, ErrCaddyNotApplied, lastErr)
}

// domainRoute is the cleaned, render-ready form of a stored domain rule.
type domainRoute struct {
	Hostname string // scheme/port stripped
	Upstream string // validated DNS host of the upstream, without port
	Path     string // validated path matcher ("/" = whole host)
}

// buildDomainRoute cleans and validates a stored domain rule for Caddyfile
// generation. It fails for entries that must not be interpolated into the file
// (invalid hostname, target or port) as defense-in-depth behind the API write
// boundaries, so a stored row can never inject configuration.
func (r *Reconciler) buildDomainRoute(d Domain) (domainRoute, error) {
	host := cleanHostname(d.Hostname)
	if host == "" {
		return domainRoute{}, errors.New("empty hostname")
	}
	if strings.ContainsAny(host, caddyfileMetachars) {
		return domainRoute{}, fmt.Errorf("hostname %q contains invalid characters", host)
	}

	if err := ValidateContainerPort(d.ContainerPort); err != nil {
		return domainRoute{}, err
	}

	// Render-ready field validation (defense in depth behind the API write
	// boundaries): a stored row with a Caddyfile-metacharacter path prefix or
	// basic-auth user is skipped entirely rather than escaping the sanitizer.
	cleanPath := strings.TrimSpace(d.PathPrefix)
	if cleanPath == "" {
		cleanPath = "/"
	}
	if err := ValidatePathPrefix(cleanPath); err != nil {
		return domainRoute{}, err
	}
	if err := ValidateBasicAuthUser(d.BasicAuthUser); err != nil {
		return domainRoute{}, err
	}

	upstreamHost := "127.0.0.1"
	if target := strings.TrimSpace(d.TargetContainer); target != "" {
		if err := ValidateTargetContainer(target); err != nil {
			return domainRoute{}, err
		}
		upstreamHost = target
	} else if svcID := strings.TrimSpace(d.ServiceID); svcID != "" {
		if err := ValidateTargetContainer(svcID); err != nil {
			return domainRoute{}, err
		}
		upstreamHost = svcID
	}

	// Intelligent Podman Pod DNS resolution:
	// In Podman Netavark DNS, all containers in a Pod share the network namespace,
	// and ONLY the Pod name (e.g. 'pod_cluster-demo') is registered in DNS.
	// Dialing individual member container names yields 'bad address' (502 Bad Gateway).
	if r.serviceResolver != nil {
		var targetSvc *ServiceMeta
		if d.ServiceID != "" {
			if s, err := r.serviceResolver(context.Background(), d.ServiceID); err == nil && s != nil {
				targetSvc = s
			}
		}
		if targetSvc == nil && d.TargetContainer != "" {
			if s, err := r.serviceResolver(context.Background(), d.TargetContainer); err == nil && s != nil {
				targetSvc = s
			}
		}

		if targetSvc != nil {
			if targetSvc.Type == "pod" {
				podHost := canonicalPodHost(targetSvc.Name)
				if strings.TrimSpace(targetSvc.PodID) != "" {
					podHost = canonicalPodHost(targetSvc.PodID)
				} else if strings.TrimSpace(targetSvc.ID) != "" && podHost == "pod_pod-service" {
					podHost = canonicalPodHost(targetSvc.ID)
				}
				upstreamHost = podHost
			} else if targetSvc.InPod || targetSvc.PodID != "" {
				podHost := canonicalPodHost(targetSvc.Name)
				if strings.TrimSpace(targetSvc.PodID) != "" {
					podHost = canonicalPodHost(targetSvc.PodID)
				}
				upstreamHost = podHost
			} else if targetSvc.Type == "quadlet" && d.TargetContainer != "" {
				// Multi-container Quadlet stacks name member containers
				// "<serviceID>-<member>" so two stacks never collide on short
				// aliases like "caddy", "admin", or "web" on gopod-net.
				shortTarget := strings.TrimSpace(d.TargetContainer)
				prefix := strings.TrimSpace(targetSvc.ID) + "-"
				if targetSvc.ID != "" && !strings.HasPrefix(shortTarget, prefix) {
					upstreamHost = prefix + shortTarget
				}
			} else if targetSvc.Type == "compose" && d.TargetContainer != "" {
				// Compose deployments attach every member to gopod-net using
				// the same deterministic stack-unique alias as Quadlet. Legacy
				// targets that are already namespaced ("<id>-...", "<id>_...")
				// or opaque container names are preserved by the idempotent helper.
				upstreamHost = compose.CanonicalServiceAlias(targetSvc.ID, strings.TrimSpace(d.TargetContainer))
				if upstreamHost == "" {
					upstreamHost = strings.TrimSpace(d.TargetContainer)
				}
			}
		}
	}

	return domainRoute{Hostname: host, Upstream: upstreamHost, Path: cleanPath}, nil
}

// adminSocketPath extracts the filesystem path from a "unix://" configured
// admin URL. Accepted forms: unix:///run/x.sock, unix:/run/x.sock,
// unix//run/x.sock (Caddyfile literal already normalized upstream).
func adminSocketPath(raw string) string {
	value := strings.TrimSpace(raw)
	value = strings.TrimPrefix(value, "unix:")
	value = strings.TrimPrefix(value, "unix")
	value = strings.TrimLeft(value, "/")
	if value == "" {
		return ""
	}
	return "/" + value
}

// adminRequestURL maps a configured admin endpoint to a request-usable HTTP
// URL. Unix-socket endpoints get the pseudo host "http://unix": the custom
// transport dials the socket path and the URL host is ignored.
func adminRequestURL(adminURL string) string {
	if isAdminUDS(adminURL) {
		return "http://unix"
	}
	return adminURL
}

// isAdminUDS reports whether the configured admin endpoint is a unix domain
// socket rather than a TCP address.
func isAdminUDS(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return strings.HasPrefix(trimmed, "unix:") || strings.HasPrefix(trimmed, "unix/")
}

// adminListenAddress derives the admin API bind address for the generated
// Caddyfile.
//
// Precedence:
//  1. Unix socket (CADDY_ADMIN_URL=unix://...): the bind is a filesystem
//     path, not an IP — the generated Caddyfile uses Caddy's
//     "admin unix//<path>" form. This is the recommended default for every
//     deployment shape (Quadlet pod, standalone Quadlet, compose, host): no TCP
//     port exists at all, access is governed by filesystem permissions, and it
//     works identically whether GOPOD and Caddy share a pod network namespace
//     or live in separate containers joined by a shared volume mount.
//  2. CADDY_ADMIN_HOST override: narrows the TCP bind to localhost or one
//     specific IP. Wildcards (0.0.0.0 / ::) and unix sockets are rejected.
//  3. Host-mode default (the default when the configured endpoint is
//     loopback): the admin API only needs the loopback interface.
//  4. Containerized legacy endpoint (CADDY_ADMIN_URL=http://caddy:2019):
//     GOPOD and Caddy live in separate network namespaces joined only by a
//     shared docker/podman network, so a non-loopback bind is required for the
//     API to stay reachable. Unix sockets should be preferred instead; this
//     mode is kept for backward compatibility.

func (r *Reconciler) ReadCurrentCaddyfile() string {
	candidates := []string{
		r.caddyfilePath,
		"./caddy/Caddyfile",
		"/etc/caddy/Caddyfile",
	}
	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			return string(data)
		}
	}
	return r.GenerateCaddyfile(nil)
}

// GetAdminURL returns the configured Caddy Admin API endpoint.
func (r *Reconciler) GetAdminURL() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.adminURL
}
