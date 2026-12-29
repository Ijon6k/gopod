package services

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/podman"
)

func startFakePodmanUnix(t *testing.T, handler http.HandlerFunc) *podman.Client {
	t.Helper()
	sockPath := filepath.Join(t.TempDir(), "podman.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	return podman.NewClient(sockPath)
}

func disableUserManagerForTest(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GOPOD_USER_BUS", filepath.Join(t.TempDir(), "missing-bus.sock"))
	busProbeMu.Lock()
	prevOK, prevAt := busProbeOK, busProbeAt
	busProbeOK = false
	busProbeAt = time.Now()
	busProbeMu.Unlock()
	t.Cleanup(func() {
		busProbeMu.Lock()
		busProbeOK = prevOK
		busProbeAt = prevAt
		busProbeMu.Unlock()
	})
}

// TestPhase1_DeployServiceRoutesPromotedPodToQuadlet verifies that a Pod
// promoted to Quadlet (SourceType="pod", Type="quadlet", RuntimeTarget="quadlet")
// routes to deployQuadlet instead of deployPod, while an un-promoted Pod with
// persisted QuadletConfig still routes to deployPod.
func TestPhase1_DeployServiceRoutesPromotedPodToQuadlet(t *testing.T) {
	disableUserManagerForTest(t)

	var mu sync.Mutex
	var podCreateCalls int
	client := startFakePodmanUnix(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Libpod-Api-Version", "5.0.0")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			_, _ = w.Write([]byte("OK"))
		case strings.Contains(r.URL.Path, "/pods/create"):
			mu.Lock()
			podCreateCalls++
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"pod-new"}`))
		case strings.Contains(r.URL.Path, "/pods/") && strings.HasSuffix(r.URL.Path, "/start"):
			w.WriteHeader(http.StatusOK)
		case strings.Contains(r.URL.Path, "/pods/json"):
			_, _ = w.Write([]byte(`[]`))
		case strings.Contains(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		case strings.Contains(r.URL.Path, "/pods/"):
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(r.URL.Path, "/containers/"):
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	t.Run("promoted pod executes deployQuadlet and stages unit files", func(t *testing.T) {
		dataDir := t.TempDir()
		quadletDir := t.TempDir()
		t.Setenv("QUADLET_DIR", quadletDir)
		lm := NewLogManager(dataDir)
		d := NewDeployer(client, nil, lm, dataDir)

		svc := Service{
			ID:            "svc-promoted-pod-1",
			ProjectID:     "proj-1",
			Name:          "promoted-stack",
			Type:          "quadlet",
			SourceType:    "pod",
			RuntimeTarget: "quadlet",
			QuadletConfig: "# File: promoted-app.container\n[Container]\nContainerName=promoted-app\nImage=docker.io/library/nginx:alpine\n",
		}
		_, _ = d.DeployService(context.Background(), svc, "dep-promo-1")
		if _, err := os.Stat(filepath.Join(quadletDir, "promoted-app.container")); err != nil {
			t.Fatalf("expected promoted pod to route through deployQuadlet and write unit file: %v", err)
		}
		if podCreateCalls != 0 {
			t.Fatalf("promoted pod must not hit deployPod /pods/create, got %d calls", podCreateCalls)
		}
	})

	t.Run("unpromoted pod with persisted QuadletConfig still runs deployPod and preserves QuadletConfig", func(t *testing.T) {
		dataDir := t.TempDir()
		t.Setenv("QUADLET_DIR", t.TempDir())
		tempDB := filepath.Join(t.TempDir(), "pod_preserve.db")
		database, err := db.Open(tempDB)
		if err != nil {
			t.Fatalf("open sqlite: %v", err)
		}
		t.Cleanup(func() { database.Close() })

		repo := NewSQLiteRepository(database.DB)
		lm := NewLogManager(dataDir)
		d := NewDeployer(client, nil, lm, dataDir)
		d.repo = repo
		ws := NewWorkloadService(repo, d, lm)

		ctx := context.Background()
		if _, err := database.DB.Exec("INSERT INTO projects (id, name) VALUES ('proj-pod', 'Pod Project')"); err != nil {
			t.Fatalf("insert project: %v", err)
		}
		created, err := ws.CreateService(ctx, Service{
			ID:        "svc-pod-persist",
			ProjectID: "proj-pod",
			Name:      "web-pod",
			Type:      "pod",
			Port:      80,
			HostPort:  8088,
			Status:    "ready",
		})
		if err != nil {
			t.Fatalf("create service: %v", err)
		}
		if created.PodID != PodNameForService(*created) {
			t.Fatalf("CreateService must initialize PodID=%q for pod service, got %q", PodNameForService(*created), created.PodID)
		}

		dep, err := ws.Deploy(ctx, created.ID, "manual")
		if err != nil {
			t.Fatalf("Deploy returned error: %v", err)
		}
		storedDep, err := repo.GetDeployment(ctx, dep.ID)
		if err != nil || storedDep == nil {
			t.Fatalf("get deployment: %v", err)
		}
		if storedDep.Status != "success" {
			t.Fatalf("expected persisted deployment status=success, got %q", storedDep.Status)
		}

		updated, err := repo.Get(ctx, created.ID)
		if err != nil || updated == nil {
			t.Fatalf("get updated service: %v", err)
		}
		if strings.TrimSpace(updated.QuadletConfig) == "" || !strings.Contains(updated.QuadletConfig, "[Pod]") {
			t.Fatalf("expected persisted [Pod] QuadletConfig after Deploy, got %q", updated.QuadletConfig)
		}
	})
}

// TestPhase1_BatchRuntimeStatusFallbackRunning verifies that when no systemd
// user manager is available, BatchRuntimeStatus falls through to Podman
// container/pod state instead of hardcoding "stopped".
func TestPhase1_BatchRuntimeStatusFallbackRunning(t *testing.T) {
	disableUserManagerForTest(t)

	client := startFakePodmanUnix(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Libpod-Api-Version", "5.0.0")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			_, _ = w.Write([]byte("OK"))
		case strings.Contains(r.URL.Path, "/containers/json"):
			containers := []map[string]any{
				{
					"Id":     "c1234567890ab",
					"Names":  []string{"/svc-qfallback"},
					"State":  "running",
					"Status": "Up 5 minutes",
					"Labels": map[string]string{"io.gopod.service": "svc-qfallback", "io.gopod.project": "proj-1"},
				},
			}
			_ = json.NewEncoder(w).Encode(containers)
		case strings.Contains(r.URL.Path, "/pods/json"):
			pods := []map[string]any{
				{
					"Id":     "p1234567890ab",
					"Name":   "pod_svc-pod-only",
					"Status": "Running",
					"Labels": map[string]string{"io.gopod.service": "svc-pod-only", "io.gopod.project": "proj-1"},
				},
			}
			_ = json.NewEncoder(w).Encode(pods)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	d := NewDeployer(client, nil, nil, t.TempDir())
	svcs := []Service{
		{
			ID:            "svc-qfallback",
			ProjectID:     "proj-1",
			Name:          "qfallback",
			Type:          "quadlet",
			RuntimeTarget: "quadlet",
			QuadletConfig: "[Container]\nImage=alpine:latest\n",
		},
		{
			ID:            "svc-pod-only",
			ProjectID:     "proj-1",
			Name:          "pod-only",
			Type:          "pod",
			QuadletConfig: "[Pod]\nPodName=pod_svc-pod-only\n",
		},
	}

	got := d.BatchRuntimeStatus(context.Background(), svcs)
	if got["svc-qfallback"] != "running" {
		t.Fatalf("expected fallback quadlet BatchRuntimeStatus=running, got %q", got["svc-qfallback"])
	}
	if got["svc-pod-only"] != "running" {
		t.Fatalf("expected empty pod with QuadletConfig BatchRuntimeStatus=running, got %q", got["svc-pod-only"])
	}
}

// TestPhase1_ParseQuadletSeparatesPrivilegedAndSecurityLabelDisable ensures
// disabling SELinux labels no longer silently escalates to --privileged.
func TestPhase1_ParseQuadletSeparatesPrivilegedAndSecurityLabelDisable(t *testing.T) {
	selinuxOnly := "[Container]\nImage=alpine:latest\nSecurityLabelDisable=true\n"
	parsed := ParseQuadlet(selinuxOnly)
	if !parsed.SecurityLabelDisable {
		t.Fatalf("expected SecurityLabelDisable=true")
	}
	if parsed.Privileged {
		t.Fatalf("SecurityLabelDisable=true must NOT set Privileged=true")
	}

	privOnly := "[Container]\nImage=alpine:latest\nPodmanArgs=--cpus=1.00 --privileged\n"
	parsedPriv := ParseQuadlet(privOnly)
	if !parsedPriv.Privileged {
		t.Fatalf("expected PodmanArgs=--privileged to set Privileged=true")
	}
	if parsedPriv.SecurityLabelDisable {
		t.Fatalf("PodmanArgs=--privileged alone must not flip SecurityLabelDisable")
	}

	adv := &ServiceAdvancedConfig{}
	adv.Security.Privileged = false
	adv.Security.SELinuxLabel = "disable"
	gen := Service{
		ID:        "svc-sec",
		ProjectID: "proj-sec",
		Name:      "secapp",
		Type:      "quadlet",
		Image:     "alpine:latest",
		Advanced:  adv,
	}
	d := NewDeployer(nil, nil, nil, t.TempDir())
	unit := d.generateDefaultQuadletContent(context.Background(), gen, "secapp")
	if strings.Contains(unit, "--privileged") {
		t.Fatalf("SELinuxLabel=disable must not generate --privileged:\n%s", unit)
	}
	if !strings.Contains(unit, "SecurityLabelDisable=true") {
		t.Fatalf("expected SecurityLabelDisable=true in generated unit:\n%s", unit)
	}
}

// TestPhase1_StopServicePodWithQuadletAndMultiUnitStart ensures StopService stops
// pod_<serviceID> safely without touching foreign same-named pods, and StartService
// invokes systemctl start for every unit candidate in a multi-unit bundle.
func TestPhase1_StopServicePodWithQuadletAndMultiUnitStart(t *testing.T) {
	t.Run("stop pod with QuadletConfig uses PodNameForService and respects ownership", func(t *testing.T) {
		disableUserManagerForTest(t)

		var mu sync.Mutex
		var stoppedPods []string
		client := startFakePodmanUnix(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Libpod-Api-Version", "5.0.0")
			switch {
			case strings.HasSuffix(r.URL.Path, "/_ping"):
				_, _ = w.Write([]byte("OK"))
			case strings.Contains(r.URL.Path, "/pods/json"):
				pods := []map[string]any{
					{
						"Id":     "pod-ours",
						"Name":   "pod_svc-our-pod",
						"Status": "Running",
						"Labels": map[string]string{"io.gopod.service": "svc-our-pod", "io.gopod.project": "proj-a"},
					},
					{
						"Id":     "pod-foreign",
						"Name":   "web",
						"Status": "Running",
						"Labels": map[string]string{"io.gopod.service": "svc-other-pod", "io.gopod.project": "proj-b"},
					},
				}
				_ = json.NewEncoder(w).Encode(pods)
			case strings.Contains(r.URL.Path, "/containers/json"):
				_, _ = w.Write([]byte(`[]`))
			case strings.Contains(r.URL.Path, "/pods/") && strings.HasSuffix(r.URL.Path, "/stop"):
				mu.Lock()
				stoppedPods = append(stoppedPods, r.URL.Path)
				mu.Unlock()
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})

		d := NewDeployer(client, nil, nil, t.TempDir())
		svc := Service{
			ID:            "svc-our-pod",
			ProjectID:     "proj-a",
			Name:          "web",
			Type:          "pod",
			QuadletConfig: "# File: pod_svc-our-pod.pod\n[Pod]\nPodName=pod_svc-our-pod\n",
		}
		if err := d.StopService(context.Background(), svc); err != nil {
			t.Fatalf("StopService failed: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		joined := strings.Join(stoppedPods, ",")
		if !strings.Contains(joined, "/pods/pod_svc-our-pod/stop") {
			t.Fatalf("expected StopService to stop pod_svc-our-pod, got calls: %v", stoppedPods)
		}
		if strings.Contains(joined, "/pods/web/stop") {
			t.Fatalf("StopService must not stop foreign same-named pod 'web', got calls: %v", stoppedPods)
		}
	})

	t.Run("StartService starts all units in multi-unit quadlet bundle", func(t *testing.T) {
		binDir := t.TempDir()
		logFile := filepath.Join(t.TempDir(), "systemctl.log")
		script := "#!/bin/sh\necho \"$*\" >> \"" + logFile + "\"\nexit 0\n"
		if err := os.WriteFile(filepath.Join(binDir, "systemctl"), []byte(script), 0o755); err != nil {
			t.Fatalf("write fake systemctl: %v", err)
		}
		t.Setenv("PATH", binDir)
		t.Setenv("GOPOD_USER_BUS", filepath.Join(t.TempDir(), "missing-bus.sock"))

		d := NewDeployer(nil, nil, nil, t.TempDir())
		svc := Service{
			ID:        "svc-multi-q",
			ProjectID: "proj-q",
			Name:      "stack",
			Type:      "quadlet",
			QuadletConfig: `# File: pod_stack.pod
[Pod]
PodName=pod_stack
---
# File: web.container
[Container]
ContainerName=web
Image=nginx:alpine
Pod=pod_stack.pod
---
# File: db.container
[Container]
ContainerName=db
Image=postgres:16
Pod=pod_stack.pod`,
		}
		if err := d.StartService(context.Background(), svc); err != nil {
			t.Fatalf("StartService failed: %v", err)
		}
		raw, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("read systemctl log: %v", err)
		}
		logged := string(raw)
		for _, want := range []string{"pod_stack-pod.service", "web.service", "db.service"} {
			if !strings.Contains(logged, want) {
				t.Fatalf("expected StartService to invoke systemctl start for %s; got:\n%s", want, logged)
			}
		}
	})
}
