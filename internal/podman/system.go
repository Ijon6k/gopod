package podman

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func readRootStorageStats() (usedGB, totalGB float64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil || st.Blocks == 0 || st.Bsize <= 0 {
		return 0, 0
	}
	blockSize := float64(st.Bsize)
	totalBytes := float64(st.Blocks) * blockSize
	usedBytes := float64(st.Blocks-st.Bfree) * blockSize
	if usedBytes < 0 {
		usedBytes = 0
	}
	const gb = 1024 * 1024 * 1024
	return usedBytes / gb, totalBytes / gb
}

// HostMemoryInfo represents memory metrics read from /proc/meminfo.
type HostMemoryInfo struct {
	MemTotal     int64
	MemFree      int64
	MemAvailable int64
	Buffers      int64
	Cached       int64
	SReclaimable int64
	SwapTotal    int64
	SwapFree     int64
}

func readHostMemInfo() (*HostMemoryInfo, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return nil, err
	}
	info := &HostMemoryInfo{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		val, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			continue
		}
		valBytes := val * 1024
		switch key {
		case "MemTotal":
			info.MemTotal = valBytes
		case "MemFree":
			info.MemFree = valBytes
		case "MemAvailable":
			info.MemAvailable = valBytes
		case "Buffers":
			info.Buffers = valBytes
		case "Cached":
			info.Cached = valBytes
		case "SReclaimable":
			info.SReclaimable = valBytes
		case "SwapTotal":
			info.SwapTotal = valBytes
		case "SwapFree":
			info.SwapFree = valBytes
		}
	}
	return info, nil
}

// GetSystemInfo retrieves system & podman info (cached for a 2s TTL so
// concurrent dashboards/SSE streams collapse to one host probe per window).
func (c *Client) GetSystemInfo(ctx context.Context) (*SystemInfo, error) {
	ttl := c.sysInfoTTL
	if ttl <= 0 {
		ttl = 2 * time.Second
	}

	c.sysInfoMu.Lock()
	defer c.sysInfoMu.Unlock()

	if c.sysInfoCache != nil && time.Since(c.sysInfoCachedAt) < ttl {
		cp := *c.sysInfoCache
		return &cp, nil
	}

	info, err := c.getSystemInfoUncached(ctx)
	if err != nil {
		return nil, err
	}
	if info != nil {
		cp := *info
		c.sysInfoCache = &cp
		c.sysInfoCachedAt = time.Now()
	}
	return info, nil
}

func (c *Client) getSystemInfoUncached(ctx context.Context) (*SystemInfo, error) {
	if c.httpClient != nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://d/"+c.libpodVersion()+"/libpod/info", nil)
		if err == nil {
			resp, cancel, err := c.do(ctx, readTimeout, req)
			if err == nil {
				defer cancel()
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var raw struct {
						Host struct {
							CPUs          int    `json:"cpus"`
							Hostname      string `json:"hostname"`
							Kernel        string `json:"kernel"`
							MemTotal      int64  `json:"memTotal"`
							MemFree       int64  `json:"memFree"`
							SwapTotal     int64  `json:"swapTotal"`
							SwapFree      int64  `json:"swapFree"`
							CgroupVersion string `json:"cgroupVersion"`
							Uptime        string `json:"uptime"`
							Security      struct {
								Rootless        bool `json:"rootless"`
								SELinuxEnabled  bool `json:"selinuxEnabled"`
								AppArmorEnabled bool `json:"apparmorEnabled"`
							} `json:"security"`
							CPUUtilization struct {
								UserPercent   float64 `json:"userPercent"`
								SystemPercent float64 `json:"systemPercent"`
							} `json:"cpuUtilization"`
							Distribution struct {
								Distribution string `json:"distribution"`
								Version      string `json:"version"`
							} `json:"distribution"`
						} `json:"host"`
						Store struct {
							ContainerStore struct {
								Number  int `json:"number"`
								Running int `json:"running"`
								Stopped int `json:"stopped"`
							} `json:"containerStore"`
						} `json:"store"`
						Version struct {
							Version string `json:"version"`
						} `json:"version"`
					}
					if err := json.NewDecoder(resp.Body).Decode(&raw); err == nil {
						memTotal := raw.Host.MemTotal
						memFree := raw.Host.MemFree
						var memAvailable int64
						swapTotal := raw.Host.SwapTotal
						swapFree := raw.Host.SwapFree

						if memInfo, err := readHostMemInfo(); err == nil && memInfo.MemTotal > 0 {
							memTotal = memInfo.MemTotal
							memFree = memInfo.MemFree
							memAvailable = memInfo.MemAvailable
							if memAvailable <= 0 {
								memAvailable = memInfo.MemFree + memInfo.Buffers + memInfo.Cached + memInfo.SReclaimable
							}
							if memInfo.SwapTotal > 0 {
								swapTotal = memInfo.SwapTotal
								swapFree = memInfo.SwapFree
							}
						} else {
							memAvailable = memFree
						}

						memUsed := memTotal - memAvailable
						if memUsed < 0 {
							memUsed = 0
						}
						swapUsed := swapTotal - swapFree
						if swapUsed < 0 {
							swapUsed = 0
						}

						cpuUsed := raw.Host.CPUUtilization.UserPercent + raw.Host.CPUUtilization.SystemPercent

						osName := raw.Host.Distribution.Distribution
						if raw.Host.Distribution.Version != "" {
							osName += " " + raw.Host.Distribution.Version
						}

						storageUsedGB, storageTotalGB := readRootStorageStats()

						ipInfo := DetectHostIPInfo()
						return &SystemInfo{
							IP:              ipInfo.IP,
							LocalIP:         ipInfo.LocalIP,
							IPIsPublic:      ipInfo.IsPublic,
							Hostname:        raw.Host.Hostname,
							OS:              osName,
							Kernel:          raw.Host.Kernel,
							VCPU:            raw.Host.CPUs,
							CPUUsage:        cpuUsed,
							MemoryTotal:     memTotal,
							MemoryFree:      memFree,
							MemoryAvailable: memAvailable,
							MemoryUsed:      memUsed,
							MemUsedGB:       float64(memUsed) / (1024 * 1024 * 1024),
							MemTotalGB:      float64(memTotal) / (1024 * 1024 * 1024),
							MemAvailableGB:  float64(memAvailable) / (1024 * 1024 * 1024),
							SwapTotal:       swapTotal,
							SwapFree:        swapFree,
							SwapUsed:        swapUsed,
							SwapUsedMB:      float64(swapUsed) / (1024 * 1024),
							SwapTotalGB:     float64(swapTotal) / (1024 * 1024 * 1024),
							StorageUsedGB:   storageUsedGB,
							StorageTotalGB:  storageTotalGB,
							PodmanVersion:   raw.Version.Version,
							Engine:          "podman",
							EngineVersion:   raw.Version.Version,
							Rootless:        raw.Host.Security.Rootless,
							RunningCount:    raw.Store.ContainerStore.Running,
							StoppedCount:    raw.Store.ContainerStore.Stopped,
							TotalCount:      raw.Store.ContainerStore.Number,
							Uptime:          raw.Host.Uptime,
							CgroupVersion:   raw.Host.CgroupVersion,
							SELinuxEnabled:  raw.Host.Security.SELinuxEnabled,
							AppArmorEnabled: raw.Host.Security.AppArmorEnabled,
						}, nil
					}
				}
			}
		}
	}

	// CLI fallback
	info, cliErr := c.getSystemInfoCLI(ctx)
	if cliErr == nil {
		return info, nil
	}
	// The socket and the CLI are both unavailable; the host may be a Docker
	// machine. Probe Docker so the interface can label the host engine
	// honestly instead of failing blind.
	if dockerInfo, dockerErr := c.getDockerSystemInfo(ctx); dockerErr == nil {
		return dockerInfo, nil
	}
	return nil, cliErr
}

func (c *Client) getSystemInfoCLI(ctx context.Context) (*SystemInfo, error) {
	cmd := exec.CommandContext(ctx, "podman", "info", "--format", "json")
	c.SetupCmdEnv(cmd)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("podman info failed: %w", err)
	}

	var raw map[string]interface{}
	if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
		return nil, err
	}

	host, _ := raw["host"].(map[string]interface{})
	store, _ := raw["store"].(map[string]interface{})
	sec, _ := host["security"].(map[string]interface{})
	if sec == nil {
		sec, _ = raw["security"].(map[string]interface{})
	}
	ver, _ := raw["version"].(map[string]interface{})

	cpus := int(getFloat(host, "cpus"))
	memTotal := int64(getFloat(host, "memTotal"))
	memFree := int64(getFloat(host, "memFree"))
	var memAvailable int64
	swapTotal := int64(getFloat(host, "swapTotal"))
	swapFree := int64(getFloat(host, "swapFree"))

	if memInfo, err := readHostMemInfo(); err == nil && memInfo.MemTotal > 0 {
		memTotal = memInfo.MemTotal
		memFree = memInfo.MemFree
		memAvailable = memInfo.MemAvailable
		if memAvailable <= 0 {
			memAvailable = memInfo.MemFree + memInfo.Buffers + memInfo.Cached + memInfo.SReclaimable
		}
		if memInfo.SwapTotal > 0 {
			swapTotal = memInfo.SwapTotal
			swapFree = memInfo.SwapFree
		}
	} else {
		memAvailable = memFree
	}

	memUsed := memTotal - memAvailable
	if memUsed < 0 {
		memUsed = 0
	}
	swapUsed := swapTotal - swapFree
	if swapUsed < 0 {
		swapUsed = 0
	}

	cpuUtil, _ := host["cpuUtilization"].(map[string]interface{})
	cpuUsed := getFloat(cpuUtil, "userPercent") + getFloat(cpuUtil, "systemPercent")

	dist, _ := host["distribution"].(map[string]interface{})
	osName := getString(dist, "distribution")
	if v := getString(dist, "version"); v != "" {
		osName += " " + v
	}

	cstore, _ := store["containerStore"].(map[string]interface{})
	storageUsedGB, storageTotalGB := readRootStorageStats()

	ipInfo := DetectHostIPInfo()
	return &SystemInfo{
		IP:              ipInfo.IP,
		LocalIP:         ipInfo.LocalIP,
		IPIsPublic:      ipInfo.IsPublic,
		Hostname:        getString(host, "hostname"),
		OS:              osName,
		Kernel:          getString(host, "kernel"),
		VCPU:            cpus,
		CPUUsage:        cpuUsed,
		MemoryTotal:     memTotal,
		MemoryFree:      memFree,
		MemoryAvailable: memAvailable,
		MemoryUsed:      memUsed,
		MemUsedGB:       float64(memUsed) / (1024 * 1024 * 1024),
		MemTotalGB:      float64(memTotal) / (1024 * 1024 * 1024),
		MemAvailableGB:  float64(memAvailable) / (1024 * 1024 * 1024),
		SwapTotal:       swapTotal,
		SwapFree:        swapFree,
		SwapUsed:        swapUsed,
		SwapUsedMB:      float64(swapUsed) / (1024 * 1024),
		SwapTotalGB:     float64(swapTotal) / (1024 * 1024 * 1024),
		StorageUsedGB:   storageUsedGB,
		StorageTotalGB:  storageTotalGB,
		PodmanVersion:   getString(ver, "Version"),
		Engine:          "podman",
		EngineVersion:   getString(ver, "Version"),
		Rootless:        getBool(sec, "rootless"),
		RunningCount:    int(getFloat(cstore, "running")),
		StoppedCount:    int(getFloat(cstore, "stopped")),
		TotalCount:      int(getFloat(cstore, "number")),
		Uptime:          getString(host, "uptime"),
		CgroupVersion:   getString(host, "cgroupVersion"),
		SELinuxEnabled:  getBool(sec, "selinuxEnabled"),
		AppArmorEnabled: getBool(sec, "apparmorEnabled"),
	}, nil
}

// getDockerSystemInfo reports basic host and engine facts through the Docker
// CLI. gopod manages workloads over the Podman socket, so this path only
// feeds the descriptive system info: what it guarantees is that the user
// interface labels the host engine correctly on Docker-only machines
// instead of reporting an offline Podman daemon.
func (c *Client) getDockerSystemInfo(ctx context.Context) (*SystemInfo, error) {
	cmd := exec.CommandContext(ctx, "docker", "info", "--format", "json")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("docker info failed: %w", err)
	}

	var raw struct {
		Hostname        string `json:"Hostname"`
		OperatingSystem string `json:"OperatingSystem"`
		KernelVersion   string `json:"KernelVersion"`
		NCPU            int    `json:"NCPU"`
		MemTotal        int64  `json:"MemTotal"`
		ServerVersion   string `json:"ServerVersion"`
		CgroupVersion   string `json:"CgroupVersion"`
		Containers      int    `json:"Containers"`
		ContainersRun   int    `json:"ContainersRunning"`
		ContainersStop  int    `json:"ContainersStopped"`
		SystemTime      string `json:"SystemTime"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
		return nil, err
	}

	// Docker reports total memory but no availability window; prefer the
	// host meminfo numbers when they exist so memory fields stay consistent
	// with the Podman path.
	memTotal := raw.MemTotal
	memAvailable := memTotal
	memUsed := int64(0)
	if memInfo, err := readHostMemInfo(); err == nil && memInfo.MemTotal > 0 {
		memTotal = memInfo.MemTotal
		memAvailable = memInfo.MemAvailable
		if memAvailable <= 0 {
			memAvailable = memInfo.MemFree + memInfo.Buffers + memInfo.Cached + memInfo.SReclaimable
		}
		memUsed = memTotal - memAvailable
		if memUsed < 0 {
			memUsed = 0
		}
	} else if memUsed < 0 {
		memUsed = 0
	}

	storageUsedGB, storageTotalGB := readRootStorageStats()
	ipInfo := DetectHostIPInfo()
	return &SystemInfo{
		IP:              ipInfo.IP,
		LocalIP:         ipInfo.LocalIP,
		IPIsPublic:      ipInfo.IsPublic,
		Hostname:        raw.Hostname,
		OS:              raw.OperatingSystem,
		Kernel:          raw.KernelVersion,
		VCPU:            raw.NCPU,
		MemoryTotal:     memTotal,
		MemoryFree:      memTotal - memUsed,
		MemoryAvailable: memAvailable,
		MemoryUsed:      memUsed,
		MemUsedGB:       float64(memUsed) / (1024 * 1024 * 1024),
		MemTotalGB:      float64(memTotal) / (1024 * 1024 * 1024),
		MemAvailableGB:  float64(memAvailable) / (1024 * 1024 * 1024),
		StorageUsedGB:   storageUsedGB,
		StorageTotalGB:  storageTotalGB,
		Engine:          "docker",
		EngineVersion:   raw.ServerVersion,
		RunningCount:    raw.ContainersRun,
		StoppedCount:    raw.ContainersStop,
		TotalCount:      raw.Containers,
		CgroupVersion:   raw.CgroupVersion,
	}, nil
}

// HostIPInfo distinguishes the server's external/public IP (used for DNS A records)
// from its outbound interface IP (which inside rootless Podman bridge networking is
// typically a container-private 10.89.x.x address).
type HostIPInfo struct {
	IP       string
	LocalIP  string
	IsPublic bool
}

var (
	publicIPMu       sync.RWMutex
	cachedPublicIP   string
	cachedPublicAt   time.Time
	cachedPublicTTL  = 10 * time.Minute
	cachedFailureTTL = 60 * time.Second
)

func isPublicRoutableIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	// Reject RFC 6598 shared/CGNAT space (100.64.0.0/10) as direct inbound server IP.
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return false
		}
	}
	return true
}

func detectLocalInterfaceIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80") //nolint:noctx // short local probe with its own timeout
	if err == nil {
		defer conn.Close()
		if udpAddr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			ip := udpAddr.IP
			if !ip.IsLoopback() && !ip.IsUnspecified() {
				return ip.String()
			}
		}
	}
	return "127.0.0.1"
}

func lookupPublicIP() string {
	if testing.Testing() {
		return ""
	}
	now := time.Now()
	publicIPMu.RLock()
	cached := cachedPublicIP
	fetchedAt := cachedPublicAt
	publicIPMu.RUnlock()

	if cached != "" && now.Sub(fetchedAt) < cachedPublicTTL {
		return cached
	}
	if cached == "" && !fetchedAt.IsZero() && now.Sub(fetchedAt) < cachedFailureTTL {
		return ""
	}

	endpoints := []string{
		"https://api.ipify.org",
		"https://ipv4.icanhazip.com",
		"https://checkip.amazonaws.com",
	}
	client := &http.Client{
		Timeout: 1800 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	var resolved string
	for _, endpoint := range endpoints {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "gopod")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(string(body)))
		if ip != nil && ip.To4() != nil && isPublicRoutableIP(ip) {
			resolved = ip.String()
			break
		}
	}

	publicIPMu.Lock()
	cachedPublicIP = resolved
	cachedPublicAt = time.Now()
	publicIPMu.Unlock()
	return resolved
}

// DetectHostIPInfo resolves the host's public IP for DNS records alongside its
// local/container interface IP.
func DetectHostIPInfo() HostIPInfo {
	localIP := detectLocalInterfaceIP()

	for _, envKey := range []string{"PUBLIC_IP", "SERVER_IP", "HOST_IP"} {
		if raw := strings.TrimSpace(os.Getenv(envKey)); raw != "" {
			if parsed := net.ParseIP(raw); parsed != nil {
				return HostIPInfo{
					IP:       parsed.String(),
					LocalIP:  localIP,
					IsPublic: isPublicRoutableIP(parsed),
				}
			}
			return HostIPInfo{
				IP:       raw,
				LocalIP:  localIP,
				IsPublic: false,
			}
		}
	}

	if pub := lookupPublicIP(); pub != "" {
		return HostIPInfo{
			IP:       pub,
			LocalIP:  localIP,
			IsPublic: true,
		}
	}

	parsedLocal := net.ParseIP(localIP)
	return HostIPInfo{
		IP:       localIP,
		LocalIP:  localIP,
		IsPublic: isPublicRoutableIP(parsedLocal),
	}
}

// PruneSystem cleans up gopod-owned stopped containers, dangling images, and
// unused podman networks. It deliberately avoids the coarse
// /libpod/system/prune and `podman system prune` verbs: those act host-wide
// and would delete stopped containers gopod does not own. Networks are pruned
// without an ownership filter because an engine refuses to remove a network
// still referenced by any container — no data can ride on it.
func (c *Client) PruneSystem(ctx context.Context) error {
	var errs []string
	if err := c.PruneContainers(ctx); err != nil {
		errs = append(errs, "container prune: "+err.Error())
	}
	if err := c.PruneImages(ctx, false); err != nil {
		errs = append(errs, "dangling image prune: "+err.Error())
	}
	if err := c.PruneNetworks(ctx); err != nil {
		errs = append(errs, "network prune: "+err.Error())
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// PruneNetworks removes podman networks no container references, via the
// libpod API when available and the CLI verb otherwise.
func (c *Client) PruneNetworks(ctx context.Context) error {
	if c.httpClient != nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://d/"+c.libpodVersion()+"/libpod/networks/prune", nil)
		if err != nil {
			return err
		}
		resp, cancel, err := c.do(ctx, pruneTimeout, req)
		if err != nil {
			return fmt.Errorf("podman network prune failed: %w", err)
		}
		defer cancel()
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
			return nil
		}
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("podman network prune failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	// `podman network prune` only removes networks not referenced by any
	// container; nothing host-wide can be destroyed by it.
	cmd := exec.CommandContext(ctx, "podman", "network", "prune", "-f")
	c.SetupCmdEnv(cmd)
	return cmd.Run()
}

// PruneBuilds removes dangling images and build cache left behind by image
// builds. Podman exposes no dedicated libpod builder-prune REST endpoint, so
// the CLI verb is used; when it is unavailable it degrades to a plain
// dangling-image prune so a cleanup run never hard-fails on this step.
func (c *Client) PruneBuilds(ctx context.Context) error {
	if _, err := exec.LookPath("podman"); err != nil {
		return c.PruneImages(ctx, false)
	}
	cmd := exec.CommandContext(ctx, "podman", "builder", "prune", "-f")
	c.SetupCmdEnv(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		if fallbackErr := c.PruneImages(ctx, false); fallbackErr == nil {
			return nil
		}
		return fmt.Errorf("podman builder prune failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// GetDiskUsage queries Podman disk usage across images, containers, and volumes.
func (c *Client) GetDiskUsage(ctx context.Context) ([]SystemDiskUsage, error) {
	cmd := exec.CommandContext(ctx, "podman", "system", "df", "--format", "json")
	c.SetupCmdEnv(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("podman system df failed: %w", err)
	}

	var rawList []SystemDiskUsage
	if err := json.Unmarshal(out, &rawList); err != nil {
		return nil, err
	}
	return sanitizeDiskUsage(rawList), nil
}

func sanitizeDiskUsage(raw []SystemDiskUsage) []SystemDiskUsage {
	out := make([]SystemDiskUsage, len(raw))
	for i, item := range raw {
		sizeClamped := false
		if item.RawSize < 0 {
			item.RawSize = 0
			sizeClamped = true
		}

		reclaimClamped := false
		if item.RawReclaimable < 0 {
			item.RawReclaimable = 0
			reclaimClamped = true
		} else if item.RawReclaimable > item.RawSize {
			item.RawReclaimable = item.RawSize
			reclaimClamped = true
		}

		if sizeClamped || needsDiskFormatFix(item.Size) {
			item.Size = formatDiskBytes(item.RawSize)
		}
		if reclaimClamped || needsDiskFormatFix(item.Reclaimable) {
			if item.RawReclaimable <= 0 {
				item.Reclaimable = "0 B"
			} else if item.RawSize > 0 {
				pct := int((float64(item.RawReclaimable) / float64(item.RawSize)) * 100.0)
				if pct < 0 {
					pct = 0
				} else if pct > 100 {
					pct = 100
				}
				item.Reclaimable = fmt.Sprintf("%s (%d%%)", formatDiskBytes(item.RawReclaimable), pct)
			} else {
				item.Reclaimable = formatDiskBytes(item.RawReclaimable)
			}
		}
		out[i] = item
	}
	return out
}

func needsDiskFormatFix(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	return strings.Contains(trimmed, "-") ||
		strings.Contains(trimmed, "e+") ||
		strings.Contains(trimmed, "e-") ||
		strings.Contains(trimmed, "E+") ||
		strings.Contains(trimmed, "E-")
}

func formatDiskBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	suffixes := []string{"KB", "MB", "GB", "TB", "PB"}
	val := float64(b) / float64(div)
	if val >= 100 {
		return fmt.Sprintf("%.0f %s", val, suffixes[exp])
	}
	if val >= 10 {
		return fmt.Sprintf("%.1f %s", val, suffixes[exp])
	}
	return fmt.Sprintf("%.2f %s", val, suffixes[exp])
}
