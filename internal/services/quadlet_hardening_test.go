package services

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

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
