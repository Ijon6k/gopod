package services

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func TestCloneServiceAndRBAC(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("GOPOD_ENCRYPTION_KEY", "unit-test-clone-service-key")
	if err := crypto.InitMasterKey(tmpDir); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(tmpDir, "clone.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	_, err = database.DB.Exec(`
		INSERT INTO projects (id, name) VALUES ('proj-a', 'Alpha'), ('proj-b', 'Beta');
	`)
	if err != nil {
		t.Fatalf("seed projects: %v", err)
	}

	repo := NewSQLiteRepository(database.DB)
	svc := NewWorkloadService(repo, nil, nil)

	orig, err := svc.CreateService(ctx, Service{
		ProjectID:     "proj-a",
		Name:          "api",
		Type:          "application",
		Image:         "nginx:alpine",
		Port:          8080,
		PodID:         "pod-old",
		InPod:         true,
		Status:        "running",
		WebhookSecret: "wh-secret-original",
		BuildArgs:     []string{"FOO=bar"},
		EnvVars: []EnvVar{
			{Key: "APP_MODE", Value: "prod", Secret: false},
			{Key: "DB_PASS", Value: "secret-db-pass", Secret: true},
		},
		EnvRaw: "APP_MODE=prod\nDB_PASS=secret-db-pass",
	})
	if err != nil {
		t.Fatalf("CreateService: %v", err)
	}

	// 1. Default clone copies env, clears runtime/webhook identity
	copyEnvTrue := true
	cloned, err := svc.CloneService(ctx, orig.ID, CloneServiceInput{
		Name:            "api-staging",
		TargetProjectID: "proj-b",
		CopyEnv:         &copyEnvTrue,
	})
	if err != nil {
		t.Fatalf("CloneService (copyEnv=true): %v", err)
	}
	if cloned.ID == orig.ID || cloned.Name != "api-staging" || cloned.ProjectID != "proj-b" {
		t.Fatalf("unexpected cloned identity: %+v", cloned)
	}
	if cloned.Status != "stopped" || cloned.PodID != "" || cloned.InPod || cloned.WebhookSecret != "" {
		t.Fatalf("expected runtime & webhook fields cleared, got status=%q pod=%q inPod=%v whSec=%q", cloned.Status, cloned.PodID, cloned.InPod, cloned.WebhookSecret)
	}
	if len(cloned.EnvVars) != 2 || cloned.EnvVars[1].Value != "secret-db-pass" || !cloned.EnvVars[1].Secret {
		t.Fatalf("expected encrypted env vars copied, got %+v", cloned.EnvVars)
	}

	// 2. Clone with CopyEnv=false drops env vars
	copyEnvFalse := false
	clonedNoEnv, err := svc.CloneService(ctx, orig.ID, CloneServiceInput{
		CopyEnv: &copyEnvFalse,
	})
	if err != nil {
		t.Fatalf("CloneService (copyEnv=false): %v", err)
	}
	if clonedNoEnv.Name != "api-copy" || clonedNoEnv.ProjectID != "proj-a" || len(clonedNoEnv.EnvVars) != 0 {
		t.Fatalf("unexpected clone without env: %+v", clonedNoEnv)
	}

	// 3. HTTP RBAC: unauthenticated -> 401; viewer without canCreateServices -> 403
	authSvc := auth.NewService(auth.NewSQLiteRepository(database.DB))
	_, _, _ = authSvc.SetupAdminWithMeta(ctx, "Admin", "admin@local.dev", "adminpass123", "127.0.0.1", "test")
	ac := auth.NewAccessChecker(database.DB)
	_, _ = ac.CreateManagedUser(ctx, auth.CreateUserRequest{
		Name: "Viewer", Email: "viewer@local.dev", Password: "viewerpass123", Role: "member",
		ProjectScopes: []auth.ProjectScope{{ProjectID: "proj-a"}},
	})
	_, viewerTok, _ := authSvc.Login(ctx, "viewer@local.dev", "viewerpass123")

	mw := auth.NewMiddleware(authSvc)
	mw.SetAccessChecker(ac)
	h := NewHandler(svc, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	body, _ := json.Marshal(CloneServiceInput{Name: "api-unauth"})
	req := httptest.NewRequest(http.MethodPost, "/api/services/"+orig.ID+"/clone", bytes.NewReader(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/services/"+orig.ID+"/clone", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+viewerTok)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer without canCreateServices, got %d: %s", w.Code, w.Body.String())
	}
}
