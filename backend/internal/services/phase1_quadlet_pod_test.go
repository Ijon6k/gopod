package services

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopod/internal/db"
)

func TestComposeToQuadletNamespacesMembersAndSanitizesInjection(t *testing.T) {
	d := NewDeployer(nil, nil, nil, t.TempDir())

	compose := `
services:
  web:
    image: nginx:alpine
    command: "sh -c 'echo ok'\nPrivileged=true"
    environment:
      - "FOO=bar\nExec=/bin/evil"
    ports:
      - "8080:80"
  db:
    image: postgres:16-alpine
`

	svcA := Service{
		ID:          "svc-proj-a",
		ProjectID:   "proj-a",
		Name:        "stack",
		Type:        "compose",
		ComposeYaml: compose,
	}
	svcB := Service{
		ID:          "svc-proj-b",
		ProjectID:   "proj-b",
		Name:        "stack",
		Type:        "compose",
		ComposeYaml: compose,
	}

	outA := d.generateDefaultQuadletContent(context.Background(), svcA, QuadletUnitName(svcA))
	outB := d.generateDefaultQuadletContent(context.Background(), svcB, QuadletUnitName(svcB))

	if !strings.Contains(outA, "# File: svc-proj-a-web.container") || !strings.Contains(outA, "ContainerName=svc-proj-a-web") {
		t.Fatalf("expected namespaced web container in svcA, got:\n%s", outA)
	}
	if !strings.Contains(outB, "# File: svc-proj-b-web.container") || !strings.Contains(outB, "ContainerName=svc-proj-b-web") {
		t.Fatalf("expected namespaced web container in svcB, got:\n%s", outB)
	}
	if !strings.Contains(outA, "PodName=pod_svc-proj-a") || !strings.Contains(outB, "PodName=pod_svc-proj-b") {
		t.Fatalf("expected distinct PodName per compose service")
	}

	// Ensure newline/CR injection cannot introduce standalone Quadlet directives
	for _, line := range strings.Split(outA, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Privileged=") {
			t.Fatalf("unexpected newline-injected Privileged directive: %q", trimmed)
		}
		if strings.HasPrefix(trimmed, "Exec=/bin/evil") {
			t.Fatalf("unexpected newline-injected Exec directive: %q", trimmed)
		}
	}
}

func TestCancelServiceDeploymentReleasesLock(t *testing.T) {
	tempDB := filepath.Join(t.TempDir(), "cancel_lock.db")
	database, err := db.Open(tempDB)
	if err != nil {
		t.Fatalf("failed to open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	ctx := context.Background()
	if _, err := database.DB.Exec(`INSERT INTO projects (id, name) VALUES ('proj-cancel', 'Cancel Test')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}

	repo := NewSQLiteRepository(database.DB)
	svc := Service{
		ID:        "svc-cancel-1",
		ProjectID: "proj-cancel",
		Name:      "web",
		Type:      "image",
		Image:     "nginx:alpine",
		Status:    "deploying",
	}
	if err := repo.Create(ctx, svc); err != nil {
		t.Fatalf("create service: %v", err)
	}

	dep := Deployment{
		ID:        "dep-locked-1",
		ProjectID: svc.ProjectID,
		ServiceID: svc.ID,
		Number:    1,
		Trigger:   "manual",
		Status:    "building",
		StartedAt: time.Now().UTC(),
	}
	if err := repo.CreateDeployment(ctx, dep); err != nil {
		t.Fatalf("create deployment: %v", err)
	}

	lm := NewLogManager(t.TempDir())
	ws := NewWorkloadService(repo, NewDeployer(nil, nil, lm, t.TempDir()), lm)

	// Simulate an in-flight deployment holding the lock without leaving a goroutine behind.
	if holder := ws.tryAcquireDeploy(svc.ID, dep.ID); holder != "" {
		t.Fatalf("expected clean initial lock, got holder %q", holder)
	}
	canceled := false
	ws.activeCancels.Store(dep.ID, context.CancelFunc(func() { canceled = true }))
	ws.activeServiceDeps.Store(svc.ID, dep.ID)

	// Confirm concurrent StartDeploy rejects with ErrDeployInProgress while locked.
	if _, err := ws.StartDeploy(ctx, svc.ID, "manual"); !errors.Is(err, ErrDeployInProgress) {
		t.Fatalf("expected ErrDeployInProgress while locked, got %v", err)
	}

	// Cancel must invoke the cancel func, mark the DB deployment cancelled, and release deployLocks.
	if _, err := ws.CancelServiceDeployment(ctx, svc.ID); err != nil {
		t.Fatalf("CancelServiceDeployment failed: %v", err)
	}
	if !canceled {
		t.Fatalf("expected active cancel func to be called")
	}

	if holder := ws.tryAcquireDeploy(svc.ID, "dep-after-cancel"); holder != "" {
		t.Fatalf("expected deploy lock to be released after cancel, still held by %q", holder)
	}
	ws.releaseDeploy(svc.ID, "dep-after-cancel")

	gotDep, err := repo.GetDeployment(ctx, dep.ID)
	if err != nil {
		t.Fatalf("get deployment: %v", err)
	}
	if gotDep.Status != "cancelled" {
		t.Fatalf("expected cancelled deployment status, got %q", gotDep.Status)
	}
}
