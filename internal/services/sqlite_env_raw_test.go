package services

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

func TestServiceEnvRawEncryptedPersistedAndUpdatable(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "envraw.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO projects (id, name) VALUES ('proj-raw', 'Raw')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	repo := NewSQLiteRepository(database.DB)
	ctx := context.Background()
	raw := "# comment\nDB_PASSWORD=topsecret\n"
	svc, err := NewWorkloadService(repo, nil, nil).CreateService(ctx, Service{
		ID:        "svc-raw",
		ProjectID: "proj-raw",
		Name:      "raw",
		Type:      "compose",
		EnvVars:   []EnvVar{{Key: "DB_PASSWORD", Value: "topsecret", Secret: true}},
		EnvRaw:    raw,
	})
	if err != nil {
		t.Fatalf("create service: %v", err)
	}
	if svc.EnvRaw != raw {
		t.Fatalf("create did not retain raw env: %q", svc.EnvRaw)
	}
	var storedRaw string
	if err := database.QueryRow(`SELECT env_raw FROM services WHERE id = ?`, "svc-raw").Scan(&storedRaw); err != nil {
		t.Fatalf("query env_raw: %v", err)
	}
	if storedRaw == raw || strings.Contains(storedRaw, "topsecret") {
		t.Fatalf("env_raw must be encrypted at rest, got %q", storedRaw)
	}
	got, err := repo.Get(ctx, "svc-raw")
	if err != nil || got == nil || got.EnvRaw != raw {
		t.Fatalf("get raw env mismatch: %+v err=%v", got, err)
	}
	updatedRaw := "# updated\nDB_PASSWORD=newsecret\nAPP_PORT=8080\n"
	got.EnvRaw = updatedRaw
	got.EnvVars = []EnvVar{{Key: "DB_PASSWORD", Value: "newsecret", Secret: true}, {Key: "APP_PORT", Value: "8080"}}
	if err := repo.Update(ctx, *got); err != nil {
		t.Fatalf("update: %v", err)
	}
	reloaded, err := repo.Get(ctx, "svc-raw")
	if err != nil || reloaded == nil || reloaded.EnvRaw != updatedRaw {
		t.Fatalf("updated raw env mismatch: %+v err=%v", reloaded, err)
	}
}
