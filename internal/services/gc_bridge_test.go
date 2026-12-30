package services

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/podman"
)

type bridgeFakeGCRuntime struct {
	containers     []podman.ContainerItem
	volumes        []podman.VolumeItem
	df             []podman.SystemDiskUsage
	dangling       *podman.DanglingImageStat
	imagePrunes    []bool
	containerPrune int
	buildPrunes    int
	deletedVolumes []string
}

func (f *bridgeFakeGCRuntime) GetContainers(context.Context) ([]podman.ContainerItem, error) {
	return f.containers, nil
}
func (f *bridgeFakeGCRuntime) GetVolumes(context.Context) ([]podman.VolumeItem, error) {
	return f.volumes, nil
}
func (f *bridgeFakeGCRuntime) GetDiskUsage(context.Context) ([]podman.SystemDiskUsage, error) {
	return f.df, nil
}
func (f *bridgeFakeGCRuntime) GetDanglingImages(context.Context) (*podman.DanglingImageStat, error) {
	return f.dangling, nil
}
func (f *bridgeFakeGCRuntime) PruneImages(_ context.Context, all bool) error {
	f.imagePrunes = append(f.imagePrunes, all)
	return nil
}
func (f *bridgeFakeGCRuntime) PruneContainers(context.Context) error {
	f.containerPrune++
	return nil
}
func (f *bridgeFakeGCRuntime) PruneBuilds(context.Context) error {
	f.buildPrunes++
	return nil
}
func (f *bridgeFakeGCRuntime) DeleteVolume(_ context.Context, name string, _ bool) error {
	f.deletedVolumes = append(f.deletedVolumes, name)
	return nil
}

func TestWorkloadServiceGCBridgeAndHandlers(t *testing.T) {
	tempDir := t.TempDir()
	dataDir := filepath.Join(tempDir, "data")
	systemdDir := filepath.Join(tempDir, "systemd")
	stagingDir := filepath.Join(dataDir, "quadlets")
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		t.Fatalf("mkdir staging: %v", err)
	}
	if err := os.MkdirAll(systemdDir, 0o755); err != nil {
		t.Fatalf("mkdir systemd: %v", err)
	}
	t.Setenv("QUADLET_DIR", systemdDir)

	database, err := db.Open(filepath.Join(tempDir, "gc-bridge.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	if _, err := database.ExecContext(ctx, `INSERT INTO projects (id, name) VALUES ('proj-gc', 'GC')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	repo := NewSQLiteRepository(database.DB)
	if err := repo.Create(ctx, Service{ID: "svc-live", ProjectID: "proj-gc", Name: "live", Type: "container"}); err != nil {
		t.Fatalf("create service: %v", err)
	}

	staleStaging := filepath.Join(stagingDir, "gone-staging.container")
	staleSystemd := filepath.Join(systemdDir, "gone-systemd.container")
	liveUnit := filepath.Join(systemdDir, "live.container")
	if err := os.WriteFile(staleStaging, []byte("[Container]\nLabel=io.gopod.service=svc-gone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleSystemd, []byte("[Container]\nLabel=io.gopod.service=svc-gone-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(liveUnit, []byte("[Container]\nLabel=io.gopod.service=svc-live\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	d := NewDeployer(nil, nil, nil, dataDir)
	ws := NewWorkloadService(repo, d, nil)

	// Nil podman client must not panic or look like a non-nil typed-nil interface.
	if ws.gcClient() != nil {
		t.Fatalf("expected nil gcClient when deployer has nil podmanClient")
	}
	nilRes, err := ws.RunGC(ctx, GCScopeImages, false, nil)
	if err != nil || len(nilRes.Errors) != 1 || nilRes.Errors[0] != "podman runtime unavailable" {
		t.Fatalf("unexpected RunGC result with nil client: res=%+v err=%v", nilRes, err)
	}

	fake := &bridgeFakeGCRuntime{
		dangling: &podman.DanglingImageStat{Count: 2, Bytes: 2048},
		containers: []podman.ContainerItem{
			{ID: "stopped-owned", State: "exited", Labels: map[string]string{"io.gopod.service": "svc-gone"}},
			{ID: "stopped-foreign", State: "exited"},
		},
		volumes: []podman.VolumeItem{
			{Name: "vol-live", Labels: map[string]string{"io.gopod.service": "svc-live"}},
			{Name: "vol-orphan", Labels: map[string]string{"io.gopod.service": "svc-gone"}},
		},
		df: []podman.SystemDiskUsage{
			{Type: "Images", RawReclaimable: 4096},
		},
	}
	ws.gcRuntimeOverride = fake

	authSvc := auth.NewService(auth.NewSQLiteRepository(database.DB))
	_, adminTok, err := authSvc.SetupAdmin(ctx, "Admin", "admin@gopod.local", "adminpass123")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	h := NewHandler(ws, auth.NewMiddleware(authSvc))
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	send := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+adminTok)
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, r)
		return rr
	}

	// GET /api/system/gc/preview must wire repo, quadlet dirs, and override runtime.
	rr := send(http.MethodGet, "/api/system/gc/preview", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("preview status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var preview GCPreview
	if err := json.Unmarshal(rr.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if preview.Busy || preview.DanglingImages != 2 || preview.StoppedContainers != 1 || preview.WeightedReclaimable != 4096 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if len(preview.StaleUnitFiles) != 2 {
		t.Fatalf("expected 2 stale unit files across staging+systemd dirs, got %v", preview.StaleUnitFiles)
	}
	if len(preview.OrphanVolumes) != 1 || preview.OrphanVolumes[0] != "vol-orphan" {
		t.Fatalf("expected [vol-orphan], got %v", preview.OrphanVolumes)
	}

	// Busy via activeServiceDeps skips cleanly with HTTP 200.
	ws.activeServiceDeps.Store("svc-live", "dep-1")
	rr = send(http.MethodPost, "/api/system/gc", `{"scope":"units"}`)
	ws.activeServiceDeps.Delete("svc-live")
	if rr.Code != http.StatusOK {
		t.Fatalf("busy run status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var busyRes GCResult
	if err := json.Unmarshal(rr.Body.Bytes(), &busyRes); err != nil {
		t.Fatalf("decode busy result: %v", err)
	}
	if !busyRes.Skipped || busyRes.Reason != "deployment in progress" {
		t.Fatalf("expected skipped due to activeServiceDeps, got %+v", busyRes)
	}

	// Busy via deployLocks also skips cleanly.
	ws.deployLocks.Store("svc-live", "dep-2")
	lockRes, err := ws.RunGC(ctx, GCScopeUnits, false, nil)
	ws.deployLocks.Delete("svc-live")
	if err != nil || !lockRes.Skipped {
		t.Fatalf("expected skipped due to deployLocks, got res=%+v err=%v", lockRes, err)
	}

	// Invalid scope returns 400.
	if rr = send(http.MethodPost, "/api/system/gc", `{"scope":"invalid"}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid scope, got %d (%s)", rr.Code, rr.Body.String())
	}

	// Units run removes both stale files and preserves the live service unit.
	rr = send(http.MethodPost, "/api/system/gc", `{"scope":"units"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("units run status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var runRes GCResult
	if err := json.Unmarshal(rr.Body.Bytes(), &runRes); err != nil {
		t.Fatalf("decode run result: %v", err)
	}
	if len(runRes.UnitFilesRemoved) != 2 {
		t.Fatalf("expected 2 unit files removed, got %+v", runRes)
	}
	if _, err := os.Stat(staleStaging); !os.IsNotExist(err) {
		t.Fatalf("stale staging unit must be removed")
	}
	if _, err := os.Stat(staleSystemd); !os.IsNotExist(err) {
		t.Fatalf("stale systemd unit must be removed")
	}
	if _, err := os.Stat(liveUnit); err != nil {
		t.Fatalf("live unit must remain: %v", err)
	}
}
