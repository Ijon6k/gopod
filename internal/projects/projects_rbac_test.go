package projects

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func TestProjectsPerServiceRBACAndIDValidation(t *testing.T) {
	if err := crypto.InitMasterKey(t.TempDir()); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "projects_rbac.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	_, _, _ = authSvc.SetupAdminWithMeta(ctx, "Admin", "admin@local.dev", "adminpass123", "127.0.0.1", "test")

	projRepo := NewSQLiteRepository(database.DB)
	projSvc := NewService(projRepo)

	// Invalid IDs ("system", traversal) must be rejected cleanly.
	for _, badID := range []string{"system", "../evil", "bad/id"} {
		if _, err := projSvc.CreateProject(ctx, CreateProjectInput{ID: badID, Name: "Bad"}); err == nil {
			t.Fatalf("expected project ID %q to be rejected", badID)
		}
	}

	p, err := projSvc.CreateProject(ctx, CreateProjectInput{ID: "proj-1", Name: "Alpha"})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}

	svcRepo := services.NewSQLiteRepository(database.DB)
	if err := svcRepo.Create(ctx, services.Service{ID: "svc-allowed", ProjectID: p.ID, Name: "web", Type: "container"}); err != nil {
		t.Fatalf("create svc-allowed: %v", err)
	}
	if err := svcRepo.Create(ctx, services.Service{ID: "svc-secret", ProjectID: p.ID, Name: "vault", Type: "container", ComposeYaml: "services:\n  secret: {}\n"}); err != nil {
		t.Fatalf("create svc-secret: %v", err)
	}

	projSvc.SetProviders(func(ctx context.Context, projectID string) ([]services.Service, error) {
		return svcRepo.List(ctx, projectID)
	}, nil)

	ac := auth.NewAccessChecker(database.DB)
	if _, err := ac.CreateManagedUser(ctx, auth.CreateUserRequest{
		Name: "ScopedMember", Email: "scoped@local.dev", Password: "memberpass123", Role: "member",
		ProjectScopes: []auth.ProjectScope{{ProjectID: p.ID, ServiceIDs: []string{"svc-allowed"}}},
	}); err != nil {
		t.Fatalf("CreateManagedUser: %v", err)
	}
	_, memberTok, loginErr := authSvc.Login(ctx, "scoped@local.dev", "memberpass123")
	if loginErr != nil || memberTok == "" {
		t.Fatalf("Login failed: %v tok=%q", loginErr, memberTok)
	}

	mw := auth.NewMiddleware(authSvc)
	mw.SetAccessChecker(ac)
	h := NewHandler(projSvc, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/projects/proj-1", nil)
	req.Header.Set("Authorization", "Bearer "+memberTok)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/projects/proj-1 got %d: %s", rr.Code, rr.Body.String())
	}
	var got Project
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal project: %v", err)
	}
	if len(got.Services) != 1 || got.Services[0].ID != "svc-allowed" {
		t.Fatalf("expected only svc-allowed in project response, got %+v", got.Services)
	}
}
