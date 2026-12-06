package ingress

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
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
		ctrlPort = "8080"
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
		log.Printf("✅ Caddy ingress updated with %d domain rules via %s", validDomains, newAdminURL)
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
func formatCaddySiteHost(host string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return "[" + host + "]"
	}
	return host
}

func (r *Reconciler) adminListenAddress() string {
	if isAdminUDS(r.configuredAdminURL) {
		path := adminSocketPath(r.configuredAdminURL)
		if path != "" {
			return "unix/" + path
		}
	}
	address := "localhost:2019"
	if !isLoopbackAdminURL(r.configuredAdminURL) {
		address = "0.0.0.0:2019"
	}
	if override := strings.TrimSpace(os.Getenv("CADDY_ADMIN_HOST")); override != "" {
		if parsed, ok := parseAdminBindOverride(override); ok {
			address = parsed
		} else {
			log.Printf("[WARN] Ignoring invalid CADDY_ADMIN_HOST %q: only localhost or a specific IP address is allowed", override)
		}
	}
	return address
}

// isLoopbackAdminURL reports whether the configured admin endpoint lives on the
// same loopback interface as GOPOD (host-mode install or a shared pod network
// namespace).
func isLoopbackAdminURL(raw string) bool {
	value := strings.TrimSpace(raw)
	if value == "" || strings.HasPrefix(value, "unix:") || strings.HasPrefix(value, "unix/") {
		return true
	}
	host := value
	if u, err := url.Parse(value); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// GenerateCaddyfile constructs declarative Caddyfile configuration from domains while preserving the control plane.
func (r *Reconciler) GenerateCaddyfile(domains []Domain) string {
	var b strings.Builder

	adminListen := r.adminListenAddress()

	// Caddy's internal log file path inside container / daemon
	caddyLogFile := "/var/log/caddy/access.log"
	if envLog := os.Getenv("CADDY_CONTAINER_LOG_PATH"); envLog != "" {
		caddyLogFile = envLog
	}

	r.mu.RLock()
	currentAdminURL := r.adminURL
	panel := r.panelSettings
	r.mu.RUnlock()

	ctrlUpstream := fmt.Sprintf("127.0.0.1:%s", r.controlPort)
	if envUpstream := os.Getenv("CADDY_UPSTREAM"); envUpstream != "" {
		ctrlUpstream = envUpstream
	} else if bindHost := os.Getenv("GOPOD_BIND_HOST"); bindHost == "127.0.0.1" || bindHost == "localhost" {
		ctrlUpstream = fmt.Sprintf("127.0.0.1:%s", r.controlPort)
	} else if strings.Contains(currentAdminURL, "caddy:") || (os.Getenv("CADDY_ADMIN_URL") != "" && !strings.Contains(currentAdminURL, "127.0.0.1") && !strings.Contains(currentAdminURL, "localhost")) {
		ctrlUpstream = fmt.Sprintf("gopod:%s", r.controlPort)
	}

	fmt.Fprintf(&b, `# Auto-generated by GOPOD — Do not edit manually
{
    admin %s
}

`, adminListen)

	panelHost := strings.ToLower(sanitizePanelHost(panel.Domain))
	if panelHost != "" {
		isPanelLocal := IsLocalLoopbackHostname(panelHost)
		panelSite := formatCaddySiteHost(panelHost)
		panelAddr := panelSite
		if isPanelLocal {
			if panel.TLS {
				panelAddr = fmt.Sprintf("http://%s, https://%s", panelSite, panelSite)
			} else {
				panelAddr = "http://" + panelSite
			}
		} else if !panel.TLS {
			panelAddr = "http://" + panelSite
		}
		fmt.Fprintf(&b, "# Configured Control Plane Domain\n%s {\n    log {\n        output file %s {\n            roll_size 20MiB\n            roll_keep 7\n        }\n        format json\n    }\n", panelAddr, caddyLogFile)
		if panel.TLS && isPanelLocal {
			b.WriteString("    tls internal\n")
		}
		fmt.Fprintf(&b, "    reverse_proxy %s\n}\n\n", ctrlUpstream)
	}

	if panelHost != "" && panel.LockCatchall {
		b.WriteString("# Catch-all :80 disabled because Panel Domain Lock is active\n:80 {\n    respond \"Not Found\" 404\n}\n\n")
	} else {
		fmt.Fprintf(&b, `# Default Control Plane Dashboard Proxy
:80 {
    log {
        output file %s {
            roll_size 20MiB
            roll_keep 7
        }
        format json
    }
    reverse_proxy %s
}

`, caddyLogFile, ctrlUpstream)
	}

	type resolvedRoute struct {
		domain        Domain
		route         domainRoute
		siteAddr      string
		isLocal       bool
		basicAuthUser string
		basicAuthHash string
	}

	siteGroups := make(map[string][]resolvedRoute)
	var siteOrder []string

	for _, d := range domains {
		route, err := r.buildDomainRoute(d)
		if err != nil {
			log.Printf("[WARN] Skipping invalid domain rule %q (not written to Caddyfile): %v", d.Hostname, err)
			continue
		}
		cleanHost := route.Hostname
		if panelHost != "" && cleanHost == panelHost {
			log.Printf("[WARN] Skipping domain rule %q: collides with configured control-plane panel domain", d.Hostname)
			continue
		}

		isLocal := IsLocalLoopbackHostname(cleanHost)
		siteHost := formatCaddySiteHost(cleanHost)

		siteAddr := siteHost
		if isLocal {
			if d.TLS {
				// Allow both HTTP (port 80/8080) and HTTPS (port 443/8443) on localhost development
				siteAddr = fmt.Sprintf("http://%s, https://%s", siteHost, siteHost)
			} else {
				siteAddr = fmt.Sprintf("http://%s", siteHost)
			}
		} else if !d.TLS {
			siteAddr = "http://" + siteHost
		} else if !d.HTTPSRedirect {
			siteAddr = fmt.Sprintf("http://%s, https://%s", siteHost, siteHost)
		}

		// Compute and validate BasicAuth BEFORE opening any site block so an
		// unhashable password skips the domain cleanly without leaving a dangling '{'.
		var authUser, authHash string
		if d.BasicAuth && d.BasicAuthUser != "" {
			cleanUser := strings.TrimSpace(d.BasicAuthUser)
			passHash := strings.TrimSpace(d.BasicAuthPass)
			if passHash != "" && !strings.HasPrefix(passHash, "$2") {
				if h, err := bcrypt.GenerateFromPassword([]byte(passHash), bcrypt.DefaultCost); err == nil {
					passHash = string(h)
				} else {
					log.Printf("[WARN] Skipping domain %q: basicauth password cannot be hashed (%v) and rendering it would publish the route without protection", cleanHost, err)
					continue
				}
			}
			if cleanUser != "" && passHash != "" {
				authUser = cleanUser
				authHash = passHash
			}
		}

		if _, exists := siteGroups[siteAddr]; !exists {
			siteOrder = append(siteOrder, siteAddr)
		}
		siteGroups[siteAddr] = append(siteGroups[siteAddr], resolvedRoute{
			domain:        d,
			route:         route,
			siteAddr:      siteAddr,
			isLocal:       isLocal,
			basicAuthUser: authUser,
			basicAuthHash: authHash,
		})
	}

	writeBasicAuth := func(indent, user, hash string) {
		if user == "" || hash == "" {
			return
		}
		b.WriteString(indent + "basicauth {\n")
		b.WriteString(fmt.Sprintf("%s    %s %s\n", indent, user, hash))
		b.WriteString(indent + "}\n")
	}

	for _, siteAddr := range siteOrder {
		group := siteGroups[siteAddr]
		var enableCORS, enableHSTS, enableLocalTLS bool
		for _, item := range group {
			if item.domain.CORS {
				enableCORS = true
			}
			if item.domain.HSTS && item.domain.TLS && !item.isLocal {
				enableHSTS = true
			}
			if item.domain.TLS && item.isLocal {
				enableLocalTLS = true
			}
		}

		fmt.Fprintf(&b, "%s {\n", siteAddr)
		fmt.Fprintf(&b, "    log {\n        output file %s {\n            roll_size 20MiB\n            roll_keep 7\n        }\n        format json\n    }\n", caddyLogFile)
		b.WriteString("    encode zstd gzip\n")

		if enableCORS {
			b.WriteString("    header Access-Control-Allow-Origin *\n")
			b.WriteString("    header Access-Control-Allow-Methods \"GET, POST, PUT, DELETE, OPTIONS\"\n")
		}
		if enableHSTS {
			b.WriteString("    header Strict-Transport-Security \"max-age=31536000; includeSubDomains; preload\"\n")
		}
		if enableLocalTLS {
			b.WriteString("    tls internal\n")
		}

		if len(group) == 1 {
			item := group[0]
			writeBasicAuth("    ", item.basicAuthUser, item.basicAuthHash)
			targetUpstream := fmt.Sprintf("%s:%d", item.route.Upstream, item.domain.ContainerPort)
			if path := item.route.Path; path != "/" {
				stripOrHandle := "handle"
				if item.domain.StripPathPrefix {
					stripOrHandle = "handle_path"
				}
				b.WriteString(fmt.Sprintf("    %s %s* {\n", stripOrHandle, path))
				b.WriteString(fmt.Sprintf("        reverse_proxy %s\n", targetUpstream))
				b.WriteString("    }\n")
			} else {
				b.WriteString(fmt.Sprintf("    reverse_proxy %s\n", targetUpstream))
			}
		} else {
			// Order specific path prefixes before catch-all "/" so Caddy evaluates
			// specific handle blocks first within the single grouped site block.
			sort.SliceStable(group, func(i, j int) bool {
				pi, pj := group[i].route.Path, group[j].route.Path
				if (pi == "/") != (pj == "/") {
					return pi != "/"
				}
				return len(pi) > len(pj)
			})
			for _, item := range group {
				targetUpstream := fmt.Sprintf("%s:%d", item.route.Upstream, item.domain.ContainerPort)
				if path := item.route.Path; path != "/" {
					stripOrHandle := "handle"
					if item.domain.StripPathPrefix {
						stripOrHandle = "handle_path"
					}
					b.WriteString(fmt.Sprintf("    %s %s* {\n", stripOrHandle, path))
				} else {
					b.WriteString("    handle {\n")
				}
				writeBasicAuth("        ", item.basicAuthUser, item.basicAuthHash)
				b.WriteString(fmt.Sprintf("        reverse_proxy %s\n", targetUpstream))
				b.WriteString("    }\n")
			}
		}

		b.WriteString("}\n\n")
	}

	return b.String()
}

// ReadAccessLogs reads parsed JSON logs from disk returning the most recent entries.
func (r *Reconciler) ReadAccessLogs(limit int) []AccessLogItem {
	if limit <= 0 {
		limit = 50
	}

	candidates := []string{
		r.logFilePath,
		"./caddy/logs/access.log",
		"../caddy/logs/access.log",
		"/var/log/caddy/access.log",
	}
	if home, errHome := os.UserHomeDir(); errHome == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "share", "gopod", "logs", "access.log"))
	}

	var file *os.File
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if f, err := os.Open(p); err == nil {
			file = f
			break
		}
	}

	if file == nil {
		return []AccessLogItem{}
	}
	defer file.Close()

	// Bound disk I/O: seek to end of file if larger than tail buffer
	if fi, err := file.Stat(); err == nil {
		const bytesPerLineEstimate = 1024
		tailBytes := int64(limit * bytesPerLineEstimate * 2)
		if tailBytes < 64*1024 {
			tailBytes = 64 * 1024
		}
		if fi.Size() > tailBytes {
			_, _ = file.Seek(fi.Size()-tailBytes, io.SeekStart)
			// Discard first partial line after seek
			br := bufio.NewReader(file)
			_, _ = br.ReadString('\n')
		}
	}

	// Maintain circular buffer of the most recent lines
	lines := make([]string, 0, limit)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		text := scanner.Text()
		if len(text) == 0 {
			continue
		}
		if len(lines) < limit {
			lines = append(lines, text)
		} else {
			lines = append(lines[1:], text)
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("[WARN] Error reading access logs: %v", err)
	}

	// Parse in reverse chronological order (newest first)
	logs := make([]AccessLogItem, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		var raw map[string]interface{}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}

		req, _ := raw["request"].(map[string]interface{})
		if req == nil {
			continue
		}
		uri, _ := req["uri"].(string)
		if uri == "" {
			continue
		}

		host, _ := req["host"].(string)
		method, _ := req["method"].(string)
		remoteIP, _ := req["remote_ip"].(string)
		status, _ := raw["status"].(float64)
		duration, _ := raw["duration"].(float64)
		ts, _ := raw["ts"].(float64)

		sec := int64(ts)
		nsec := int64((ts - float64(sec)) * 1e9)
		logTime := time.Unix(sec, nsec)

		bytesSent := "—"
		if sizeVal, ok := raw["size"].(float64); ok && sizeVal > 0 {
			if sizeVal < 1024 {
				bytesSent = fmt.Sprintf("%d B", int64(sizeVal))
			} else if sizeVal < 1024*1024 {
				bytesSent = fmt.Sprintf("%.1f KB", sizeVal/1024.0)
			} else {
				bytesSent = fmt.Sprintf("%.1f MB", sizeVal/(1024.0*1024.0))
			}
		} else if bytesVal, ok := raw["bytes_read"].(float64); ok && bytesVal > 0 {
			bytesSent = fmt.Sprintf("%.1f KB", bytesVal/1024.0)
		}

		upstream := "—"
		if u, ok := raw["upstream"].(string); ok && u != "" {
			upstream = u
		} else if u, ok := raw["upstream_addr"].(string); ok && u != "" {
			upstream = u
		} else if u, ok := raw["dial"].(string); ok && u != "" {
			upstream = u
		} else if host != "" {
			upstream = host
		}

		r.mu.RLock()
		hdMap := r.hostDomainMap
		r.mu.RUnlock()

		cleanHostKey := strings.ToLower(host)
		if idx := strings.Index(cleanHostKey, ":"); idx != -1 {
			cleanHostKey = cleanHostKey[:idx]
		}

		var serviceID, projectID, serviceName string
		if d, ok := hdMap[cleanHostKey]; ok {
			serviceID = d.ServiceID
			projectID = d.ProjectID
			if d.TargetContainer != "" {
				serviceName = d.TargetContainer
			} else if d.ServiceID != "" {
				serviceName = d.ServiceID
			}
		}

		logs = append(logs, AccessLogItem{
			ID:          fmt.Sprintf("log-%d", len(logs)+1),
			Timestamp:   logTime.Format(time.RFC3339),
			TimeAgo:     timeAgo(logTime),
			ClientIP:    remoteIP,
			Method:      method,
			Host:        host,
			URI:         uri,
			Status:      int(status),
			DurationMs:  duration * 1000,
			BytesSent:   bytesSent,
			Upstream:    upstream,
			ServiceID:   serviceID,
			ProjectID:   projectID,
			ServiceName: serviceName,
		})
	}

	return logs
}

func timeAgo(t time.Time) string {
	diff := time.Since(t)
	if diff < time.Minute {
		return fmt.Sprintf("%ds ago", int(diff.Seconds()))
	}
	if diff < time.Hour {
		return fmt.Sprintf("%dm ago", int(diff.Minutes()))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(diff.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(diff.Hours()/24))
}

// ReadCurrentCaddyfile returns the active raw Caddyfile from disk.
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
