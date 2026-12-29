package storage

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
)

func TestPhase5_RestoreSnapshotBlocksCrossProjectServiceOverrideIDOR(t *testing.T) {
	tempDir := t.TempDir()
	database, err := db.Open(filepath.Join(tempDir, "storage-idor.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	_, _ = database.DB.ExecContext(ctx, `INSERT INTO projects (id, name) VALUES ('proj-a', 'Alpha'), ('proj-b', 'Beta')`)
	_, _ = database.DB.ExecContext(ctx, `INSERT INTO services (id, project_id, name, type) VALUES ('svc-a-db', 'proj-a', 'alpha-db', 'database'), ('svc-b-db', 'proj-b', 'beta-db', 'database')`)

	repo := NewSQLiteRepository(database.DB)
	svc := NewService(repo)
	svc.SetServiceScopeResolver(func(ctx context.Context, serviceID string) (string, bool) {
		if serviceID == "svc-b-db" {
			return "proj-b", true
		}
		if serviceID == "svc-a-db" {
			return "proj-a", true
		}
		return "", false
	})

	snap := VolumeSnapshot{
		ID:         "snap-a1",
		ProjectID:  "proj-a",
		ServiceID:  "svc-a-db",
		VolumeName: "db:postgres",
		Filename:   "snap-a1.sql.gz",
		Status:     "completed",
		CreatedAt:  time.Now(),
	}
	if err := repo.CreateSnapshot(ctx, snap); err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	_, _, _ = authSvc.SetupAdmin(ctx, "Admin", "admin@gopod.local", "adminpass123")
	ac := auth.NewAccessChecker(database.DB)
	member, err := ac.CreateManagedUser(ctx, auth.CreateUserRequest{
		Name:     "BackupDev",
		Email:    "backup@gopod.local",
		Password: "devpassword123",
		Role:     "member",
		Permissions: &auth.UserPermissions{
			CanManageBackups: true,
		},
		ProjectScopes: []auth.ProjectScope{{ProjectID: "proj-a", ServiceIDs: []string{"svc-a-db"}}},
	})
	if err != nil {
		t.Fatalf("CreateManagedUser: %v", err)
	}
	_, memberTok, _ := authSvc.Login(ctx, member.Email, "devpassword123")

	mw := auth.NewMiddleware(authSvc)
	mw.SetAccessChecker(ac)
	h := NewHandler(svc, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	r := httptest.NewRequest(http.MethodPost, "/api/storage/snapshots/snap-a1/restore", bytes.NewBufferString(`{"serviceId":"svc-b-db"}`))
	r.Header.Set("Authorization", "Bearer "+memberTok)
	r.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, r)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("cross-project restore ServiceID override got %d, want 403 (%s)", rr.Code, rr.Body.String())
	}
}
