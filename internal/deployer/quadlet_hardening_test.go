package deployer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInterpolateComposeString(t *testing.T) {
	env := map[string]string{
		"PORT":  "9000",
		"EMPTY": "",
		"IMG":   "rustfs/rustfs:1.0",
	}

	got, err := InterpolateComposeString("${IMG:-fallback}:${PORT:-8080}", env)
	if err != nil || got != "rustfs/rustfs:1.0:9000" {
		t.Fatalf("unexpected result: %q, err=%v", got, err)
	}

	got, err = InterpolateComposeString("${UNSET:-defaultVal}", env)
	if err != nil || got != "defaultVal" {
		t.Fatalf("expected defaultVal, got %q, err=%v", got, err)
	}

	got, err = InterpolateComposeString("${EMPTY:-fallback}/${EMPTY-emptyok}", env)
	if err != nil || got != "fallback/" {
		t.Fatalf("expected fallback/, got %q, err=%v", got, err)
	}

	got, err = InterpolateComposeString("$$LITERAL/$PORT", env)
	if err != nil || got != "$LITERAL/9000" {
		t.Fatalf("expected $LITERAL/9000, got %q, err=%v", got, err)
	}

	if _, err := InterpolateComposeString("${MISSING:?must be set}", env); err == nil || !strings.Contains(err.Error(), "must be set") {
		t.Fatalf("expected required error, got %v", err)
	}
}

func TestNormalizeQuadletVolumeAndRelativeHostResolution(t *testing.T) {
	// Preserves :ro,z without appending :Z
	if got := normalizeQuadletVolume("/srv/conf:/etc/conf:ro,z", ""); got != "/srv/conf:/etc/conf:ro,z" {
		t.Fatalf("unexpected :ro,z normalization: %q", got)
	}
	// Appends ,Z cleanly when no SELinux option present
	if got := normalizeQuadletVolume("/srv/conf:/etc/conf:ro", ""); got != "/srv/conf:/etc/conf:ro,Z" {
		t.Fatalf("unexpected :ro normalization: %q", got)
	}
	// Resolves relative ./ path against workspaceHostDir for Git-backed Compose
	if got := normalizeQuadletVolume("./infra/rustfs/bootstrap:/bootstrap:ro,z", "/host/data/compose/proj1/svc1/code"); got != "/host/data/compose/proj1/svc1/code/infra/rustfs/bootstrap:/bootstrap:ro,z" {
		t.Fatalf("unexpected git workspace resolution: %q", got)
	}
	// Leaves relative ./ unresolved when workspaceHostDir is empty (inline Compose)
	if got := normalizeQuadletVolume("./local:/data:ro,z", ""); got != "./local:/data:ro,z" {
		t.Fatalf("expected unresolved relative bind for inline compose, got %q", got)
	}
	// Promoted quadlet service with SourceType=compose and GitRepo must still resolve workspaceHostDir
	t.Setenv("HOST_DATA_DIR", "/home/hostuser/gopod-data")
	promoted := Service{
		ID:          "codeva-codeva-4fe3db",
		ProjectID:   "codeva",
		Type:        "quadlet",
		SourceType:  "compose",
		GitRepo:     "https://github.com/example/codeva.git",
		ComposePath: "compose.yaml",
		ComposeYaml: "services:\n  caddy:\n    image: caddy:2-alpine\n",
	}
	if got := resolveComposeWorkspaceHostDir("/app/data", promoted); got != "/home/hostuser/gopod-data/compose/codeva/codeva-codeva-4fe3db/code" {
		t.Fatalf("expected promoted git compose workspaceHostDir to resolve, got %q", got)
	}
}

func TestQuadletGeneratorUsesEnvironmentFileAndGitHostDataDir(t *testing.T) {
	dataDir := t.TempDir()
	quadletDir := t.TempDir()
	t.Setenv("QUADLET_DIR", quadletDir)
	t.Setenv("QUADLET_HOST_DIR", "/home/hostuser/.config/containers/systemd")
	t.Setenv("HOST_DATA_DIR", "/home/hostuser/gopod-data")

	d := &Deployer{dataDir: dataDir}
	svc := Service{
		ID:          "svc-rustfs",
		ProjectID:   "proj-1",
		Name:        "rustfs",
		Type:        "compose",
		SourceType:  "git",
		GitRepo:     "https://github.com/example/infra.git",
		ComposePath: "docker-compose.yml",
		ComposeYaml: `services:
  rustfs:
    image: ${RUSTFS_IMAGE:-rustfs/rustfs:latest}
    ports:
      - "${RUSTFS_PORT:-9000}:9000"
    volumes:
      - ./infra/rustfs/bootstrap:/bootstrap:ro,z
      - rustfs_data:/data
`,
		EnvVars: []EnvVar{
			{Key: "RUSTFS_PORT", Value: "9100"},
			{Key: "RUSTFS_SECRET_KEY", Value: "super-secret-value", Secret: true},
		},
	}

	out := d.generateDefaultQuadletContent(context.Background(), svc, "rustfs")
	if !strings.Contains(out, "Image=rustfs/rustfs:latest") {
		t.Fatalf("expected interpolated Image, got:\n%s", out)
	}
	if !strings.Contains(out, "PublishPort=9100:9000") {
		t.Fatalf("expected interpolated PublishPort=9100:9000, got:\n%s", out)
	}
	if !strings.Contains(out, "Volume=/home/hostuser/gopod-data/compose/proj-1/svc-rustfs/code/infra/rustfs/bootstrap:/bootstrap:ro,z") {
		t.Fatalf("expected HOST_DATA_DIR resolved bind volume without :Z suffix, got:\n%s", out)
	}
	if !strings.Contains(out, "EnvironmentFile=/home/hostuser/.config/containers/systemd/rustfs.env") {
		t.Fatalf("expected EnvironmentFile= directive, got:\n%s", out)
	}
	if strings.Contains(out, "super-secret-value") {
		t.Fatalf("secret env var must NOT be duplicated inline into unit file:\n%s", out)
	}
}

func TestSyncQuadletEnvFileKeepsEmptyFileWhenReferenced(t *testing.T) {
	tmp := t.TempDir()
	quadletDir := filepath.Join(tmp, "quadlets")
	systemdDir := filepath.Join(tmp, "systemd")
	if err := os.MkdirAll(quadletDir, 0755); err != nil {
		t.Fatalf("mkdir quadletDir: %v", err)
	}

	d := &Deployer{dataDir: tmp}
	svc := Service{ID: "svc-env-1", Name: "app", EnvVars: nil}
	files := map[string]string{
		"app.container": "[Unit]\nDescription=App\n[Container]\nImage=nginx:alpine\nEnvironmentFile=/etc/quadlet/app.env\n",
	}

	if err := d.syncQuadletEnvFile(svc, "app", quadletDir, systemdDir, files, nil); err != nil {
		t.Fatalf("syncQuadletEnvFile failed: %v", err)
	}
	info, err := os.Stat(filepath.Join(systemdDir, "app.env"))
	if err != nil {
		t.Fatalf("expected empty app.env to exist when referenced by EnvironmentFile=, got err: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected mode 0600, got %o", info.Mode().Perm())
	}

	// When not referenced and EnvVars is empty, the file should be removed
	unreferenced := map[string]string{
		"app.container": "[Unit]\nDescription=App\n[Container]\nImage=nginx:alpine\n",
	}
	if err := d.syncQuadletEnvFile(svc, "app", quadletDir, systemdDir, unreferenced, nil); err != nil {
		t.Fatalf("syncQuadletEnvFile unreferenced failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(systemdDir, "app.env")); !os.IsNotExist(err) {
		t.Fatalf("expected unreferenced empty app.env to be removed, stat err=%v", err)
	}
}

func TestQuadletServiceUnitNamesMultiUnitPod(t *testing.T) {
	d := &Deployer{dataDir: t.TempDir()}
	svc := Service{
		ID:            "svc-multi-1",
		ProjectID:     "proj-1",
		Name:          "stack",
		Type:          "quadlet",
		QuadletConfig: "# File: stack.pod\n[Unit]\nDescription=Pod\n[Pod]\nPodName=stack\n---\n# File: stack-api.container\n[Unit]\nDescription=API\n[Container]\nImage=nginx:alpine\nPod=stack.pod\n---\n# File: stack-db.container\n[Unit]\nDescription=DB\n[Container]\nImage=redis:alpine\nPod=stack.pod\n",
	}
	primary, members := d.quadletServiceUnitNames(context.Background(), svc)
	if primary != "stack-pod.service" {
		t.Fatalf("expected primary stack-pod.service, got %q", primary)
	}
	if len(members) != 2 || members[0] != "stack-api.service" || members[1] != "stack-db.service" {
		t.Fatalf("expected 2 member services [stack-api.service stack-db.service], got %v", members)
	}
}

func TestQuadletGeneratorMultiContainerDefaultsToBridgeNetworkAndEnvFile(t *testing.T) {
	t.Setenv("QUADLET_HOST_DIR", "/home/hostuser/.config/containers/systemd")
	d := &Deployer{dataDir: t.TempDir()}
	svc := Service{
		ID:        "codeva-codeva-4fe3db",
		ProjectID: "codeva",
		Name:      "codeva",
		Type:      "compose",
		ComposeYaml: `services:
  db:
    image: pgvector/pgvector:pg16
    environment:
      - POSTGRES_DB=codeva
  worker:
    image: ghcr.io/ijon6k/codeva-api:latest
    depends_on:
      db:
        condition: service_healthy
    environment:
      DB_HOST: db
      APP_NAME: ${APP_NAME:-Codeva ServiceHub}
  admin:
    image: ghcr.io/ijon6k/codeva-admin:latest
    ports:
      - "3001:3001"
    environment:
      PORT: "3001"
  portal:
    image: ghcr.io/ijon6k/codeva-portal:latest
  cloudflared:
    image: docker.io/cloudflare/cloudflared:latest
    profiles: ["tunnel"]
    environment:
      TUNNEL_TOKEN: ${CLOUDFLARE_TUNNEL_TOKEN:-}
`,
		EnvVars: []EnvVar{
			{Key: "APP_NAME", Value: `"Codeva ServiceHub"`},
		},
	}

	out := d.generateDefaultQuadletContent(context.Background(), svc, "codeva")
	if strings.Contains(out, ".pod") || strings.Contains(out, "Pod=") {
		t.Fatalf("multi-container compose should default to bridge network, not pod:\n%s", out)
	}
	if strings.Contains(out, "cloudflared") {
		t.Fatalf("profile-gated optional service cloudflared should be skipped by default:\n%s", out)
	}
	if !strings.Contains(out, "# File: codeva-codeva-4fe3db.network") || !strings.Contains(out, "NetworkName=codeva-codeva-4fe3db-net") {
		t.Fatalf("expected per-stack .network unit:\n%s", out)
	}
	if !strings.Contains(out, "Network=codeva-codeva-4fe3db.network") {
		t.Fatalf("expected member containers attached to stack .network:\n%s", out)
	}
	if !strings.Contains(out, "NetworkAlias=db") || !strings.Contains(out, "NetworkAlias=worker") {
		t.Fatalf("expected NetworkAlias= for compose service DNS names:\n%s", out)
	}
	if !strings.Contains(out, "After=codeva-codeva-4fe3db-db.service") || !strings.Contains(out, "Wants=codeva-codeva-4fe3db-db.service") {
		t.Fatalf("expected systemd depends_on ordering for worker -> db:\n%s", out)
	}
	if !strings.Contains(out, "PublishPort=3001:3001") {
		t.Fatalf("expected PublishPort directly on admin container in bridge mode:\n%s", out)
	}
	if !strings.Contains(out, "EnvironmentFile=/home/hostuser/.config/containers/systemd/codeva-codeva-4fe3db-worker.env") {
		t.Fatalf("expected per-member worker EnvironmentFile= directive:\n%s", out)
	}
	if !strings.Contains(out, "EnvironmentFile=/home/hostuser/.config/containers/systemd/codeva-codeva-4fe3db-admin.env") {
		t.Fatalf("expected per-member admin EnvironmentFile= directive:\n%s", out)
	}
	if strings.Contains(out, "codeva-codeva-4fe3db-portal.env") {
		t.Fatalf("portal has no compose environment block and must not receive an EnvironmentFile:\n%s", out)
	}
	if strings.Contains(out, "\nEnvironment=") {
		t.Fatalf("must NOT emit inline Environment= lines when converting compose to quadlet:\n%s", out)
	}

	// Verify syncQuadletEnvFile writes isolated per-member .env files (0600)
	quadletDir := filepath.Join(d.dataDir, "quadlets")
	systemdDir := t.TempDir()
	_ = os.MkdirAll(quadletDir, 0755)
	files := SplitQuadletUnits(out, "codeva")
	if err := d.syncQuadletEnvFile(svc, "codeva", quadletDir, systemdDir, files, nil); err != nil {
		t.Fatalf("syncQuadletEnvFile failed: %v", err)
	}
	adminEnvBytes, err := os.ReadFile(filepath.Join(systemdDir, "codeva-codeva-4fe3db-admin.env"))
	if err != nil {
		t.Fatalf("expected admin member env file: %v", err)
	}
	if string(adminEnvBytes) != "PORT=3001\n" {
		t.Fatalf("admin.env must contain ONLY PORT=3001 (no APP_NAME leak), got:\n%q", string(adminEnvBytes))
	}
	workerEnvBytes, err := os.ReadFile(filepath.Join(systemdDir, "codeva-codeva-4fe3db-worker.env"))
	if err != nil {
		t.Fatalf("expected worker member env file: %v", err)
	}
	workerEnv := string(workerEnvBytes)
	if !strings.Contains(workerEnv, "DB_HOST=db\n") || !strings.Contains(workerEnv, "APP_NAME=Codeva ServiceHub\n") {
		t.Fatalf("worker.env missing expected interpolated vars:\n%s", workerEnv)
	}

	// Explicitly opting into Pod mode should still emit .pod without inline Environment=
	svc.InPod = true
	podOut := d.generateDefaultQuadletContent(context.Background(), svc, "codeva")
	if !strings.Contains(podOut, ".pod") || !strings.Contains(podOut, "Pod=pod_codeva-codeva-4fe3db.pod") {
		t.Fatalf("expected .pod unit when InPod=true:\n%s", podOut)
	}
	if strings.Contains(podOut, "\nEnvironment=") {
		t.Fatalf("must NOT emit inline Environment= lines in pod mode:\n%s", podOut)
	}
}

func TestGetServiceJournalGracefulWithoutJournalctl(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	out, err := (&Deployer{}).GetServiceJournal(context.Background(), Service{
		ID:   "codeva-codeva-4fe3db",
		Name: "codeva",
		Type: "quadlet",
	}, 50)
	if err != nil {
		t.Fatalf("expected nil error without journalctl, got: %v", err)
	}
	if !strings.Contains(out, "not available inside the containerized GOPOD engine") {
		t.Fatalf("expected containerized journalctl notice, got:\n%s", out)
	}
	if !strings.Contains(out, "journalctl --user -u") {
		t.Fatalf("expected host journalctl hint command, got:\n%s", out)
	}
}
