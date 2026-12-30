package services

import (
	"context"
	"path/filepath"

	"github.com/ijon6k/gopod/internal/activity"
	"github.com/ijon6k/gopod/internal/gc"
	"github.com/ijon6k/gopod/internal/quadlet"
)

// Compatibility aliases for the extracted internal/gc package.
type (
	GCScope   = gc.Scope
	GCPreview = gc.Preview
	GCResult  = gc.Result
	gcRuntime = gc.RuntimeClient
)

const (
	GCScopeImages     = gc.ScopeImages
	GCScopeContainers = gc.ScopeContainers
	GCScopeBuilds     = gc.ScopeBuilds
	GCScopeUnits      = gc.ScopeUnits
	GCScopeAll        = gc.ScopeAll
)

var ParseGCScope = gc.ParseScope

// gcClient returns the runtime used by the cleanup engine, or nil when no
// podman client is configured.
func (s *WorkloadService) gcClient() gc.RuntimeClient {
	if s.gcRuntimeOverride != nil {
		return s.gcRuntimeOverride
	}
	if s.deployer == nil || s.deployer.PodmanClient() == nil {
		return nil
	}
	return s.deployer.PodmanClient()
}

// gcBusy reports whether a deployment is currently in flight. Cleanup must
// never race a deploy that is creating or replacing containers.
func (s *WorkloadService) gcBusy() bool {
	busy := false
	s.deployLocks.Range(func(_, _ any) bool {
		busy = true
		return false
	})
	if busy {
		return true
	}
	s.activeServiceDeps.Range(func(_, _ any) bool {
		busy = true
		return false
	})
	return busy
}

// knownServiceIDs returns the list of service IDs currently present in the DB.
func (s *WorkloadService) knownServiceIDs(ctx context.Context) ([]string, error) {
	if s.repo == nil {
		return nil, nil
	}
	services, err := s.repo.List(ctx, "")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(services))
	for i, svc := range services {
		ids[i] = svc.ID
	}
	return ids, nil
}

// gcQuadletDirs returns the directories that may hold gopod-owned quadlet unit
// files: the deployer's staging directory and the active systemd quadlet dir.
func (s *WorkloadService) gcQuadletDirs() []string {
	var dirs []string
	if s.deployer != nil && s.deployer.DataDir() != "" {
		dirs = append(dirs, filepath.Join(s.deployer.DataDir(), "quadlets"))
	}
	if systemdDir := quadlet.Dir(); systemdDir != "" {
		dirs = append(dirs, systemdDir)
	}
	return dirs
}

func (s *WorkloadService) gcEngine() *gc.Engine {
	return gc.NewEngine(gc.Config{
		RuntimeProvider: s.gcClient,
		ServiceLister:   s.knownServiceIDs,
		BusyChecker:     s.gcBusy,
		QuadletDirs:     s.gcQuadletDirs,
		ReloadUnits: func(ctx context.Context) {
			if s.deployer != nil && s.deployer.HasUserManager() {
				_, _ = s.deployer.SystemctlUser(ctx, "daemon-reload")
			}
		},
		EmitEvent:      emitEngineEventSafe,
		RecordActivity: activity.RecordActivity,
	})
}

// GCPreview returns a read-only inventory of reclaimable artifacts.
func (s *WorkloadService) GCPreview(ctx context.Context) (*GCPreview, error) {
	return s.gcEngine().Preview(ctx)
}

// RunGC executes one cleanup pass for the requested scope.
func (s *WorkloadService) RunGC(ctx context.Context, scope GCScope, includeVolumes bool, volumeNames []string) (*GCResult, error) {
	return s.gcEngine().Run(ctx, scope, includeVolumes, volumeNames)
}

// StartGCScheduler launches the single nightly cleanup goroutine. It is a no-op
// when GOPOD_GC_DISABLE=1. The goroutine exits with ctx.
func (s *WorkloadService) StartGCScheduler(ctx context.Context) {
	s.gcEngine().StartScheduler(ctx)
}
