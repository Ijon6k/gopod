package gc

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/podman"
)

// fakeRuntime is a deterministic stand-in for the podman client so the
// cleanup engine's decision logic can be verified without touching real
// storage.
type fakeRuntime struct {
	containers []podman.ContainerItem
	volumes    []podman.VolumeItem
	df         []podman.SystemDiskUsage
	dangling   *podman.DanglingImageStat

	imagePrunes    []bool
	containerPrune int
	buildPrunes    int
	deletedVolumes []string
}

func (f *fakeRuntime) GetContainers(context.Context) ([]podman.ContainerItem, error) {
	return f.containers, nil
}
func (f *fakeRuntime) GetVolumes(context.Context) ([]podman.VolumeItem, error) {
	return f.volumes, nil
}
func (f *fakeRuntime) GetDiskUsage(context.Context) ([]podman.SystemDiskUsage, error) {
	return f.df, nil
}
func (f *fakeRuntime) GetDanglingImages(context.Context) (*podman.DanglingImageStat, error) {
	return f.dangling, nil
}
func (f *fakeRuntime) PruneImages(_ context.Context, all bool) error {
	f.imagePrunes = append(f.imagePrunes, all)
	return nil
}
func (f *fakeRuntime) PruneContainers(context.Context) error {
	f.containerPrune++
	return nil
}
func (f *fakeRuntime) PruneBuilds(context.Context) error {
	f.buildPrunes++
	return nil
}
func (f *fakeRuntime) DeleteVolume(_ context.Context, name string, _ bool) error {
	f.deletedVolumes = append(f.deletedVolumes, name)
	return nil
}

func newTestEngine(fake *fakeRuntime, serviceIDs ...string) *Engine {
	ids := append([]string(nil), serviceIDs...)
	return NewEngine(Config{
		Runtime: fake,
		ServiceLister: func(context.Context) ([]string, error) {
			return ids, nil
		},
	})
}

func TestPreviewComputesCountsFromFixtures(t *testing.T) {
	fake := &fakeRuntime{
		dangling: &podman.DanglingImageStat{Count: 3, Bytes: 300 * 1024 * 1024},
		containers: []podman.ContainerItem{
			{ID: "a", State: "running"},
			{ID: "b", State: "exited", Labels: map[string]string{"io.gopod.service": "svc-gone"}},
			{ID: "c", State: "exited", Labels: map[string]string{"io.gopod.service": "svc-gone"}},
			// Host-wide stopped container without gopod labels: never counted,
			// because a filtered prune must never touch it.
			{ID: "d", State: "exited"},
		},
		volumes: []podman.VolumeItem{
			{Name: "known-vol", Labels: map[string]string{"io.gopod.service": "svc-known"}},
			{Name: "orphan-vol", Labels: map[string]string{"io.gopod.service": "svc-gone"}},
			{Name: "unlabeled-vol"},
		},
		df: []podman.SystemDiskUsage{
			{Type: "Images", RawReclaimable: 1000},
			{Type: "Containers", RawReclaimable: 20},
			{Type: "Local Volumes", RawReclaimable: 5000},
		},
	}
	eng := newTestEngine(fake, "svc-known")

	preview, err := eng.Preview(context.Background())
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Busy {
		t.Errorf("preview must not be busy")
	}
	if preview.DanglingImages != 3 {
		t.Errorf("dangling images = %d, want 3", preview.DanglingImages)
	}
	if preview.StoppedContainers != 2 {
		t.Errorf("stopped containers = %d, want 2", preview.StoppedContainers)
	}
	if len(preview.OrphanVolumes) != 1 || preview.OrphanVolumes[0] != "orphan-vol" {
		t.Errorf("orphan volumes = %v, want [orphan-vol]", preview.OrphanVolumes)
	}
	// Volume reclaimable bytes must never be counted (volumes are manual-only).
	if preview.WeightedReclaimable != 1020 {
		t.Errorf("weighted reclaimable = %d, want 1020 (images+containers only)", preview.WeightedReclaimable)
	}
}

func TestRunSkipsWhenDeploymentInFlight(t *testing.T) {
	fake := &fakeRuntime{dangling: &podman.DanglingImageStat{Count: 1}}
	var events []string
	eng := NewEngine(Config{
		Runtime:       fake,
		ServiceLister: func(context.Context) ([]string, error) { return []string{"svc-a"}, nil },
		BusyChecker:   func() bool { return true },
		EmitEvent: func(_ context.Context, _, _, _, _, _, action, _ string, _ any) {
			events = append(events, action)
		},
	})

	result, err := eng.Run(context.Background(), ScopeAll, false, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !result.Skipped {
		t.Fatalf("expected the run to be skipped while a deployment is in flight")
	}
	if len(fake.imagePrunes) != 0 || fake.containerPrune != 0 || fake.buildPrunes != 0 {
		t.Errorf("busy run must not prune anything: images=%v containers=%d builds=%d",
			fake.imagePrunes, fake.containerPrune, fake.buildPrunes)
	}
	if len(events) != 1 || events[0] != "gc.skipped_busy" {
		t.Errorf("events = %v, want [gc.skipped_busy]", events)
	}
}

func TestRunImagesScopePrunesDanglingOnly(t *testing.T) {
	fake := &fakeRuntime{dangling: &podman.DanglingImageStat{Count: 4}}
	eng := newTestEngine(fake, "svc-a")

	result, err := eng.Run(context.Background(), ScopeImages, false, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(fake.imagePrunes) != 1 || fake.imagePrunes[0] != false {
		t.Errorf("images scope must prune dangling only (all=false), got %v", fake.imagePrunes)
	}
	if fake.containerPrune != 0 || fake.buildPrunes != 0 {
		t.Errorf("images scope must not touch containers/builds")
	}
	if result.DanglingImages != 4 {
		t.Errorf("reported dangling images = %d, want 4", result.DanglingImages)
	}
}

func TestRunAllCoversEveryScopeButVolumes(t *testing.T) {
	fake := &fakeRuntime{
		dangling: &podman.DanglingImageStat{Count: 2},
		volumes:  []podman.VolumeItem{{Name: "v", Labels: map[string]string{"io.gopod.service": "svc-gone"}}},
	}
	eng := newTestEngine(fake, "svc-a")

	_, err := eng.Run(context.Background(), ScopeAll, false, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(fake.imagePrunes) != 1 || fake.containerPrune != 1 || fake.buildPrunes != 1 {
		t.Errorf("all scope must run images+containers+builds: images=%v containers=%d builds=%d",
			fake.imagePrunes, fake.containerPrune, fake.buildPrunes)
	}
	if len(fake.deletedVolumes) != 0 {
		t.Errorf("volumes must never be deleted without an explicit request, got %v", fake.deletedVolumes)
	}
}

func TestRunIncludeVolumesDeletesOnlyRequestedOrphans(t *testing.T) {
	fake := &fakeRuntime{
		volumes: []podman.VolumeItem{
			{Name: "orphan", Labels: map[string]string{"io.gopod.service": "svc-gone"}},
			{Name: "known", Labels: map[string]string{"io.gopod.service": "svc-a"}},
			{Name: "unlabeled"},
		},
	}
	eng := newTestEngine(fake, "svc-a")

	result, err := eng.Run(context.Background(), ScopeAll, true, []string{"orphan", "known", "unlabeled"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(fake.deletedVolumes) != 1 || fake.deletedVolumes[0] != "orphan" {
		t.Errorf("only the requested, gopod-labeled orphan volume may be deleted, got %v", fake.deletedVolumes)
	}
	if len(result.VolumesRemoved) != 1 || result.VolumesRemoved[0] != "orphan" {
		t.Errorf("result volumes removed = %v, want [orphan]", result.VolumesRemoved)
	}
}

func TestFindStaleUnitFilesOnlyMatchesGopodLabeledGoneServices(t *testing.T) {
	quadletDir := t.TempDir()
	t.Setenv("QUADLET_DIR", quadletDir)

	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(quadletDir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("known.container", "[Container]\nImage=nginx\nLabel=io.gopod.service=svc-known\n")
	write("gone.pod", "[Pod]\nPodName=pod_gone\nLabel=io.gopod.service=svc-gone\n")
	write("foreign.pod", "[Pod]\nPodName=pod_foreign\n")
	write("unrelated.txt", "io.gopod.service=svc-gone\n")

	eng := NewEngine(Config{})
	stale := eng.findStaleUnitFiles(map[string]bool{"svc-known": true})

	if len(stale) != 1 || filepath.Base(stale[0]) != "gone.pod" {
		t.Fatalf("stale unit files = %v, want [gone.pod]", stale)
	}
}

func TestRunUnitsRemovesStaleFilesAndReloads(t *testing.T) {
	quadletDir := t.TempDir()
	t.Setenv("QUADLET_DIR", quadletDir)
	stalePath := filepath.Join(quadletDir, "gone.container")
	if err := os.WriteFile(stalePath, []byte("[Container]\nImage=nginx\nLabel=io.gopod.service=svc-gone\n"), 0o644); err != nil {
		t.Fatalf("write stale: %v", err)
	}
	keepPath := filepath.Join(quadletDir, "keep.container")
	if err := os.WriteFile(keepPath, []byte("[Container]\nImage=nginx\nLabel=io.gopod.service=svc-known\n"), 0o644); err != nil {
		t.Fatalf("write keep: %v", err)
	}

	fake := &fakeRuntime{}
	reloads := 0
	var activities []string
	var events []string
	eng := NewEngine(Config{
		Runtime:       fake,
		ServiceLister: func(context.Context) ([]string, error) { return []string{"svc-known"}, nil },
		ReloadUnits:   func(context.Context) { reloads++ },
		EmitEvent: func(_ context.Context, _, _, _, _, _, action, _ string, _ any) {
			events = append(events, action)
		},
		RecordActivity: func(_ context.Context, _, action, _, _, _, _, _, _, _ string) {
			activities = append(activities, action)
		},
	})

	result, err := eng.Run(context.Background(), ScopeUnits, false, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(result.UnitFilesRemoved) != 1 || filepath.Base(result.UnitFilesRemoved[0]) != "gone.container" {
		t.Fatalf("removed unit files = %v, want [gone.container]", result.UnitFilesRemoved)
	}
	if reloads != 1 {
		t.Errorf("ReloadUnits called %d times, want 1", reloads)
	}
	if len(events) != 1 || events[0] != "gc.run" {
		t.Errorf("events = %v, want [gc.run]", events)
	}
	if len(activities) != 1 || activities[0] != "system.gc" {
		t.Errorf("activities = %v, want [system.gc]", activities)
	}
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Errorf("stale unit file must be deleted")
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Errorf("non-stale unit file must survive: %v", err)
	}
	// Unit scope alone must not prune images/containers/builds.
	if len(fake.imagePrunes) != 0 || fake.containerPrune != 0 || fake.buildPrunes != 0 {
		t.Errorf("units scope must not touch engine artifacts")
	}
}

func TestRunUnavailableRuntimeReportsError(t *testing.T) {
	eng := NewEngine(Config{})
	result, err := eng.Run(context.Background(), ScopeAll, false, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(result.Errors) != 1 || result.Errors[0] != "podman runtime unavailable" {
		t.Errorf("errors = %v, want [podman runtime unavailable]", result.Errors)
	}
}

func TestRuntimeProviderResolvesDynamically(t *testing.T) {
	var current RuntimeClient
	eng := NewEngine(Config{
		RuntimeProvider: func() RuntimeClient { return current },
	})

	res1, err := eng.Run(context.Background(), ScopeImages, false, nil)
	if err != nil {
		t.Fatalf("Run with nil runtime: %v", err)
	}
	if len(res1.Errors) != 1 || res1.Errors[0] != "podman runtime unavailable" {
		t.Fatalf("expected unavailable error, got %v", res1.Errors)
	}

	fake := &fakeRuntime{dangling: &podman.DanglingImageStat{Count: 2}}
	current = fake
	res2, err := eng.Run(context.Background(), ScopeImages, false, nil)
	if err != nil {
		t.Fatalf("Run with updated runtime: %v", err)
	}
	if res2.DanglingImages != 2 || len(fake.imagePrunes) != 1 || len(res2.Errors) != 0 {
		t.Fatalf("expected dynamic runtime to be used, got result=%+v prunes=%v", res2, fake.imagePrunes)
	}
}

func TestParseScope(t *testing.T) {
	cases := map[string]Scope{
		"":            ScopeAll,
		"all":         ScopeAll,
		"IMAGES":      ScopeImages,
		" containers": ScopeContainers,
		"builds":      ScopeBuilds,
		"units":       ScopeUnits,
	}
	for in, want := range cases {
		got, err := ParseScope(in)
		if err != nil || got != want {
			t.Errorf("ParseScope(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParseScope("bogus"); err == nil {
		t.Errorf("expected error for an invalid scope")
	}
}

func TestScheduleOverride(t *testing.T) {
	t.Setenv("GOPOD_GC_AT", "01:07")
	h, m := schedule()
	if h != 1 || m != 7 {
		t.Errorf("schedule = %02d:%02d, want 01:07", h, m)
	}
	t.Setenv("GOPOD_GC_AT", "not-a-time")
	h, m = schedule()
	if h != 23 || m != 50 {
		t.Errorf("invalid override must fall back to 23:50, got %02d:%02d", h, m)
	}
}
