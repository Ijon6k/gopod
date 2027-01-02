package ingress

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

func TestSQLiteRepositoryPopulatesServiceAndProjectNames(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "ingress-join.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	if _, err := database.DB.Exec(`INSERT INTO projects (id, name) VALUES ('proj-1', 'Selfhosted')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if _, err := database.DB.Exec(`INSERT INTO services (id, project_id, name, type) VALUES ('svc-1', 'proj-1', 'kener', 'compose')`); err != nil {
		t.Fatalf("insert service: %v", err)
	}

	repo := NewSQLiteRepository(database.DB)
	ctx := context.Background()
	if err := repo.Create(ctx, Domain{
		ID:              "dom-1",
		ProjectID:       "proj-1",
		ServiceID:       "svc-1",
		TargetContainer: "web",
		Hostname:        "status.example.com",
		ContainerPort:   3000,
		TLS:             true,
		DNSStatus:       "valid",
	}); err != nil {
		t.Fatalf("create domain: %v", err)
	}

	list, err := repo.List(ctx, "")
	if err != nil || len(list) != 1 {
		t.Fatalf("list domains: %v (len=%d)", err, len(list))
	}
	if list[0].ServiceName != "kener" || list[0].ProjectName != "Selfhosted" {
		t.Fatalf("expected service/project names kener/Selfhosted, got %q/%q", list[0].ServiceName, list[0].ProjectName)
	}

	got, err := repo.Get(ctx, "dom-1")
	if err != nil || got == nil {
		t.Fatalf("get domain: %v", err)
	}
	if got.ServiceName != "kener" || got.ProjectName != "Selfhosted" {
		t.Fatalf("get returned %q/%q", got.ServiceName, got.ProjectName)
	}
}
