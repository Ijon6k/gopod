package gc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/quadlet"
)

// The cleanup engine reclaims the artifacts gopod itself accumulates over time:
// dangling image layers from image builds, stopped containers, build cache, and
// quadlet unit files left behind by deleted services. It is deliberately
// conservative — named volumes are NEVER removed automatically (they hold user
// data), and unlabeled runtime objects are never touched because ownership is
// proven by the io.gopod.* labels.

// Scope selects which artifact classes a cleanup run may touch.
type Scope string

const (
	ScopeImages     Scope = "images"
	ScopeContainers Scope = "containers"
	ScopeBuilds     Scope = "builds"
	ScopeUnits      Scope = "units"
	ScopeAll        Scope = "all"
)

// ParseScope validates a requested scope, defaulting an empty value to "all".
func ParseScope(raw string) (Scope, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return ScopeAll, nil
	case "images":
		return ScopeImages, nil
	case "containers":
		return ScopeContainers, nil
	case "builds":
		return ScopeBuilds, nil
	case "units":
		return ScopeUnits, nil
	default:
		return "", fmt.Errorf("invalid gc scope %q (expected images, containers, builds, units, or all)", raw)
	}
}

func (s Scope) includes(part Scope) bool {
	return s == ScopeAll || s == part
}

// RuntimeClient is the subset of Podman engine operations the cleanup engine
// needs. *podman.Client satisfies it; tests substitute fakes so the destructive
// paths can be exercised without touching real storage.
type RuntimeClient interface {
	GetContainers(ctx context.Context) ([]podman.ContainerItem, error)
	GetVolumes(ctx context.Context) ([]podman.VolumeItem, error)
	GetDiskUsage(ctx context.Context) ([]podman.SystemDiskUsage, error)
	GetDanglingImages(ctx context.Context) (*podman.DanglingImageStat, error)
	PruneImages(ctx context.Context, all bool) error
	PruneContainers(ctx context.Context) error
	PruneBuilds(ctx context.Context) error
	DeleteVolume(ctx context.Context, name string, force bool) error
}

// Config supplies narrow runtime and host dependencies to Engine so it stays
// decoupled from WorkloadService, Deployer, and SQLite.
type Config struct {
	Runtime         RuntimeClient
	RuntimeProvider func() RuntimeClient
	ServiceLister   func(ctx context.Context) ([]string, error)
	BusyChecker     func() bool
	QuadletDirs     func() []string
	ReloadUnits     func(ctx context.Context)
	EmitEvent       func(ctx context.Context, level, scope, serviceID, projectID, actor, action, message string, data any)
	RecordActivity  func(ctx context.Context, actor, action, resourceType, resourceID, projectID, serviceID, status, message, ip string)
}

// Engine executes garbage collection preview, cleanup runs, and scheduling.
type Engine struct {
	cfg Config
}

// NewEngine constructs a cleanup engine with the provided dependencies.
func NewEngine(cfg Config) *Engine {
	return &Engine{cfg: cfg}
}

// Preview is a read-only inventory of what a cleanup run would reclaim.
type Preview struct {
	Busy                  bool     `json:"busy"`
	DanglingImages        int      `json:"danglingImages"`
	DanglingImageBytes    int64    `json:"danglingImageBytes"`
	StoppedContainers     int      `json:"stoppedContainers"`
	StoppedContainerNames []string `json:"stoppedContainerNames"`
	WeightedReclaimable   int64    `json:"reclaimableBytes"`
	StaleUnitFiles        []string `json:"staleUnitFiles"`
	OrphanVolumes         []string `json:"orphanVolumes"`
}

// Result reports what a cleanup run actually did.
type Result struct {
	Scope            string   `json:"scope"`
	Skipped          bool     `json:"skipped"`
	Reason           string   `json:"reason,omitempty"`
	DanglingImages   int      `json:"danglingImagesRemoved"`
	ReclaimedBytes   int64    `json:"reclaimedBytes"`
	UnitFilesRemoved []string `json:"unitFilesRemoved,omitempty"`
	VolumesRemoved   []string `json:"volumesRemoved,omitempty"`
	Errors           []string `json:"errors,omitempty"`
}

func (e *Engine) runtime() RuntimeClient {
	if e.cfg.RuntimeProvider != nil {
		return e.cfg.RuntimeProvider()
	}
	return e.cfg.Runtime
}

func (e *Engine) busy() bool {
	if e.cfg.BusyChecker == nil {
		return false
	}
	return e.cfg.BusyChecker()
}

func (e *Engine) emitEvent(ctx context.Context, level, scope, serviceID, projectID, actor, action, message string, data any) {
	if e.cfg.EmitEvent == nil {
		return
	}
	defer func() { _ = recover() }()
	e.cfg.EmitEvent(ctx, level, scope, serviceID, projectID, actor, action, message, data)
}

func (e *Engine) recordActivity(ctx context.Context, actor, action, resourceType, resourceID, projectID, serviceID, status, message, ip string) {
	if e.cfg.RecordActivity == nil {
		return
	}
	e.cfg.RecordActivity(ctx, actor, action, resourceType, resourceID, projectID, serviceID, status, message, ip)
}

// knownServiceIDs returns the set of service IDs currently present in the DB.
func (e *Engine) knownServiceIDs(ctx context.Context) (map[string]bool, error) {
	if e.cfg.ServiceLister == nil {
		return map[string]bool{}, nil
	}
	ids, err := e.cfg.ServiceLister(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(ids))
	for _, id := range ids {
		known[id] = true
	}
	return known, nil
}

// quadletDirs returns the directories that may hold gopod-owned quadlet unit
// files: any configured directories (e.g. deployer staging dir) and the active
// systemd quadlet dir.
func (e *Engine) quadletDirs() []string {
	if e.cfg.QuadletDirs != nil {
		return e.cfg.QuadletDirs()
	}
	var dirs []string
	if systemdDir := quadlet.Dir(); systemdDir != "" {
		dirs = append(dirs, systemdDir)
	}
	return dirs
}

// serviceLabelRe extracts the value of a gopod ownership label from unit text.
var serviceLabelRe = regexp.MustCompile(`io\.gopod\.service=([^\s"']+)`)

// findStaleUnitFiles returns quadlet unit files whose ownership label names a
// service whose DB row does not exist. Files without a gopod label are
// never considered: they were not written by gopod, so gopod leaves them alone.
func (e *Engine) findStaleUnitFiles(known map[string]bool) []string {
	seen := make(map[string]bool)
	var stale []string
	for _, dir := range e.quadletDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			ext := filepath.Ext(entry.Name())
			switch ext {
			case ".container", ".pod", ".volume", ".network":
			default:
				continue
			}
			full := filepath.Join(dir, entry.Name())
			if seen[full] {
				continue
			}
			data, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			match := serviceLabelRe.FindStringSubmatch(string(data))
			if len(match) != 2 {
				continue
			}
			if known[match[1]] {
				continue
			}
			seen[full] = true
			stale = append(stale, full)
		}
	}
	return stale
}

// findOrphanVolumes returns gopod-labeled volumes whose owning service is gone.
func findOrphanVolumes(volumes []podman.VolumeItem, known map[string]bool) []string {
	var orphans []string
	for _, v := range volumes {
		if v.Labels == nil {
			continue
		}
		id := v.Labels["io.gopod.service"]
		if id != "" && !known[id] {
			orphans = append(orphans, v.Name)
		}
	}
	return orphans
}

// reclaimableBytes sums the reclaimable bytes Podman reports for the artifact
// classes the cleanup engine can prune (images and containers; never volumes).
func reclaimableBytes(df []podman.SystemDiskUsage) int64 {
	var total int64
	for _, entry := range df {
		t := strings.ToLower(entry.Type)
		if strings.Contains(t, "image") || strings.Contains(t, "container") {
			total += entry.RawReclaimable
		}
	}
	return total
}

// Preview returns a read-only inventory of reclaimable artifacts.
func (e *Engine) Preview(ctx context.Context) (*Preview, error) {
	preview := &Preview{Busy: e.busy(), StoppedContainerNames: []string{}, StaleUnitFiles: []string{}, OrphanVolumes: []string{}}

	known, err := e.knownServiceIDs(ctx)
	if err != nil {
		return nil, err
	}
	preview.StaleUnitFiles = e.findStaleUnitFiles(known)
	if preview.StaleUnitFiles == nil {
		preview.StaleUnitFiles = []string{}
	}

	client := e.runtime()
	if client == nil {
		return preview, nil
	}
	if dangling, err := client.GetDanglingImages(ctx); err == nil && dangling != nil {
		preview.DanglingImages = dangling.Count
		preview.DanglingImageBytes = dangling.Bytes
	}
	if containers, err := client.GetContainers(ctx); err == nil {
		for _, c := range containers {
			// Preview must match what a filtered prune would actually delete:
			// only stopped containers owning an io.gopod label.
			if !containerIsRunning(c) && c.Labels["io.gopod.service"] != "" {
				preview.StoppedContainers++
				name := c.ID
				for _, n := range c.Names {
					if clean := strings.TrimPrefix(n, "/"); clean != "" {
						name = clean
						break
					}
				}
				preview.StoppedContainerNames = append(preview.StoppedContainerNames, name)
			}
		}
	}
	if volumes, err := client.GetVolumes(ctx); err == nil {
		preview.OrphanVolumes = findOrphanVolumes(volumes, known)
		if preview.OrphanVolumes == nil {
			preview.OrphanVolumes = []string{}
		}
	}
	if df, err := client.GetDiskUsage(ctx); err == nil {
		// Host-wide podman df figure: covers unlabeled stopped containers and
		// unused tagged images that the scoped prune (label-owned containers,
		// dangling images) will NOT delete. Displayed as "reclaimable
		// potential", not as the exact outcome — the StoppedContainers row is
		// the precisely scoped number.
		preview.WeightedReclaimable = reclaimableBytes(df)
	}
	return preview, nil
}

// containerIsRunning reports whether a container listing entry is currently
// running. Podman surfaces both a coarse Status string and a State field.
func containerIsRunning(c podman.ContainerItem) bool {
	if strings.TrimSpace(c.State) != "" {
		return strings.EqualFold(strings.TrimSpace(c.State), "running")
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.Status)), "up")
}

// Run executes one cleanup pass for the requested scope. It is a no-op when a
// deployment is in flight: racing a deploy would delete the very layers it is
// creating. Named volumes are never removed unless explicitly requested AND
// provably orphaned.
func (e *Engine) Run(ctx context.Context, scope Scope, includeVolumes bool, volumeNames []string) (*Result, error) {
	result := &Result{Scope: string(scope)}

	if e.busy() {
		result.Skipped = true
		result.Reason = "deployment in progress"
		e.emitEvent(ctx, "info", "system", "", "", "engine", "gc.skipped_busy",
			"Cleanup skipped: a deployment is in progress", map[string]any{"scope": string(scope)})
		return result, nil
	}

	client := e.runtime()
	if client == nil {
		result.Errors = append(result.Errors, "podman runtime unavailable")
		return result, nil
	}

	var before int64
	if df, err := client.GetDiskUsage(ctx); err == nil {
		before = reclaimableBytes(df)
	}

	if scope.includes(ScopeImages) {
		if dangling, err := client.GetDanglingImages(ctx); err == nil && dangling != nil {
			result.DanglingImages = dangling.Count
		}
		if err := client.PruneImages(ctx, false); err != nil {
			result.Errors = append(result.Errors, "image prune: "+err.Error())
		}
	}
	if scope.includes(ScopeBuilds) {
		if err := client.PruneBuilds(ctx); err != nil {
			result.Errors = append(result.Errors, "build prune: "+err.Error())
		}
	}
	if scope.includes(ScopeContainers) {
		if err := client.PruneContainers(ctx); err != nil {
			result.Errors = append(result.Errors, "container prune: "+err.Error())
		}
	}
	if scope.includes(ScopeUnits) {
		known, err := e.knownServiceIDs(ctx)
		if err != nil {
			result.Errors = append(result.Errors, "unit scan: "+err.Error())
		} else {
			stale := e.findStaleUnitFiles(known)
			for _, path := range stale {
				if err := os.Remove(path); err == nil {
					result.UnitFilesRemoved = append(result.UnitFilesRemoved, path)
				} else if !os.IsNotExist(err) {
					result.Errors = append(result.Errors, "unit remove "+path+": "+err.Error())
				}
			}
			if len(result.UnitFilesRemoved) > 0 && e.cfg.ReloadUnits != nil {
				e.cfg.ReloadUnits(ctx)
			}
		}
	}
	if includeVolumes && len(volumeNames) > 0 {
		known, err := e.knownServiceIDs(ctx)
		if err != nil {
			result.Errors = append(result.Errors, "volume scan: "+err.Error())
		} else if volumes, err := client.GetVolumes(ctx); err == nil {
			wanted := make(map[string]bool, len(volumeNames))
			for _, n := range volumeNames {
				wanted[strings.TrimSpace(n)] = true
			}
			for _, v := range volumes {
				if !wanted[v.Name] {
					continue
				}
				// Only provably orphaned, gopod-labeled volumes are removable.
				if v.Labels == nil || v.Labels["io.gopod.service"] == "" || known[v.Labels["io.gopod.service"]] {
					continue
				}
				if err := client.DeleteVolume(ctx, v.Name, true); err != nil {
					result.Errors = append(result.Errors, "volume remove "+v.Name+": "+err.Error())
				} else {
					result.VolumesRemoved = append(result.VolumesRemoved, v.Name)
				}
			}
		}
	}

	if df, err := client.GetDiskUsage(ctx); err == nil {
		after := reclaimableBytes(df)
		if before > after {
			result.ReclaimedBytes = before - after
		}
	}

	detail := fmt.Sprintf("Cleanup scope=%s reclaimed %d byte(s); dangling images=%d, unit files=%d, volumes=%d",
		scope, result.ReclaimedBytes, result.DanglingImages, len(result.UnitFilesRemoved), len(result.VolumesRemoved))
	e.emitEvent(ctx, "info", "system", "", "", "engine", "gc.run", detail, map[string]any{
		"scope":          string(scope),
		"reclaimedBytes": result.ReclaimedBytes,
		"danglingImages": result.DanglingImages,
		"unitFiles":      len(result.UnitFilesRemoved),
		"volumes":        len(result.VolumesRemoved),
		"errors":         result.Errors,
	})
	e.recordActivity(ctx, "engine", "system.gc", "system", "", "", "", "success", detail, "")
	return result, nil
}

// schedule reads the local nightly cleanup time (HH:MM). Defaults to 23:50.
func schedule() (hour, minute int) {
	hour, minute = 23, 50
	raw := strings.TrimSpace(os.Getenv("GOPOD_GC_AT"))
	if raw == "" {
		return hour, minute
	}
	parts := strings.SplitN(raw, ":", 2)
	if len(parts) != 2 {
		return hour, minute
	}
	h, hErr := atoiInRange(parts[0], 0, 23)
	m, mErr := atoiInRange(parts[1], 0, 59)
	if hErr != nil || mErr != nil {
		return hour, minute
	}
	return h, m
}

func atoiInRange(raw string, lo, hi int) (int, error) {
	v := 0
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &v); err != nil {
		return 0, err
	}
	if v < lo || v > hi {
		return 0, fmt.Errorf("%d out of range", v)
	}
	return v, nil
}

// schedulerScope is the scope the nightly job runs. Volumes are never
// included. Defaults to "all".
func schedulerScope() Scope {
	raw := strings.TrimSpace(os.Getenv("GOPOD_GC_SCOPE"))
	if raw == "" {
		return ScopeAll
	}
	scope, err := ParseScope(raw)
	if err != nil {
		return ScopeAll
	}
	return scope
}

// StartScheduler launches the single nightly cleanup goroutine. It is a no-op
// when GOPOD_GC_DISABLE=1. The goroutine exits with ctx.
func (e *Engine) StartScheduler(ctx context.Context) {
	if os.Getenv("GOPOD_GC_DISABLE") == "1" {
		return
	}
	hour, minute := schedule()
	scope := schedulerScope()
	go func() {
		for {
			now := time.Now()
			next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
			if !next.After(now) {
				next = next.Add(24 * time.Hour)
			}
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			runCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			if _, err := e.Run(runCtx, scope, false, nil); err != nil {
				e.emitEvent(runCtx, "error", "system", "", "", "engine", "gc.error",
					"Nightly cleanup failed: "+err.Error(), nil)
			}
			cancel()
		}
	}()
}
