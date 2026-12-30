package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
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

func TestRedactAndRestoreQuadletConfig(t *testing.T) {
	raw := `[Unit]
Description=App
[Container]
Image=nginx:alpine
Environment="APP_ENV=production"
Environment="DB_PASSWORD=top-secret-pw"
Environment="CUSTOM_KEY=hidden-val"
`
	svc := Service{
		QuadletConfig: raw,
		EnvVars: []EnvVar{
			{Key: "CUSTOM_KEY", Value: "hidden-val", Secret: true},
		},
	}
	redacted := RedactService(svc)
	if strings.Contains(redacted.QuadletConfig, "top-secret-pw") || strings.Contains(redacted.QuadletConfig, "hidden-val") {
		t.Fatalf("expected sensitive Environment= values redacted, got:\n%s", redacted.QuadletConfig)
	}
	if !strings.Contains(redacted.QuadletConfig, `Environment="APP_ENV=production"`) {
		t.Fatalf("expected non-secret env preserved, got:\n%s", redacted.QuadletConfig)
	}

	restored := RestoreRedactedQuadletConfig(redacted.QuadletConfig, raw)
	if !strings.Contains(restored, `Environment="DB_PASSWORD=top-secret-pw"`) || !strings.Contains(restored, `Environment="CUSTOM_KEY=hidden-val"`) {
		t.Fatalf("expected masked secrets restored from existing config, got:\n%s", restored)
	}
}

func TestDemoteQuadletLosslessRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	dbConn, err := db.Open(filepath.Join(tmp, "demote.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer dbConn.Close()

	if _, err := dbConn.DB.Exec(`INSERT INTO projects (id, name, description) VALUES ('proj-1', 'Test Project', '')`); err != nil {
		t.Fatalf("seed project: %v", err)
	}

	repo := NewSQLiteRepository(dbConn.DB)
	ws := NewWorkloadService(repo, nil, nil)
	ctx := context.Background()

	// 1. Git-backed Compose promoted to Quadlet -> Demote should restore type=compose + GitRepo + ComposePath + EnvVars
	gitCompose := Service{
		ID:            "svc-git-compose",
		ProjectID:     "proj-1",
		Name:          "rustfs-stack",
		Type:          "quadlet",
		RuntimeTarget: "quadlet",
		SourceType:    "git",
		GitRepo:       "https://github.com/org/private-repo.git",
		GitBranch:     "main",
		GithubAppID:   "app-123",
		ComposePath:   "infra/docker-compose.yml",
		QuadletConfig: "[Unit]\nDescription=Test\n[Container]\nImage=rustfs/rustfs:latest\n",
		EnvVars:       []EnvVar{{Key: "MINIO_ROOT_PASSWORD", Value: "s3cr3t", Secret: true}},
	}
	if err := repo.Create(ctx, gitCompose); err != nil {
		t.Fatalf("Create gitCompose: %v", err)
	}

	demoted, err := ws.DemoteQuadlet(ctx, gitCompose.ID)
	if err != nil {
		t.Fatalf("DemoteQuadlet gitCompose: %v", err)
	}
	if demoted.Type != "compose" {
		t.Fatalf("expected demoted type=compose, got %q", demoted.Type)
	}
	if demoted.GitRepo != gitCompose.GitRepo || demoted.GithubAppID != "app-123" || demoted.ComposePath != "infra/docker-compose.yml" {
		t.Fatalf("git metadata lost on demote: %+v", demoted)
	}
	if demoted.QuadletConfig != "" {
		t.Fatalf("expected QuadletConfig cleared after demote, got %q", demoted.QuadletConfig)
	}

	// 2. Database promoted to Quadlet -> Demote should restore type=database
	dbSvc := Service{
		ID:            "svc-db-1",
		ProjectID:     "proj-1",
		Name:          "postgres-main",
		Type:          "quadlet",
		RuntimeTarget: "quadlet",
		SourceType:    "database",
		Image:         "postgres:16-alpine",
		Port:          5432,
		QuadletConfig: "[Unit]\nDescription=PG\n[Container]\nImage=postgres:16-alpine\nPublishPort=5432:5432\n",
	}
	if err := repo.Create(ctx, dbSvc); err != nil {
		t.Fatalf("Create dbSvc: %v", err)
	}

	demotedDB, err := ws.DemoteQuadlet(ctx, dbSvc.ID)
	if err != nil {
		t.Fatalf("DemoteQuadlet dbSvc: %v", err)
	}
	if demotedDB.Type != "database" {
		t.Fatalf("expected demoted type=database, got %q", demotedDB.Type)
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
