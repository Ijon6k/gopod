package ingress

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
)

func TestPhase5_NonAdminBlockedFromControlPlaneAndCrossProjectTargetContainer(t *testing.T) {
	tempDir := t.TempDir()
	database, err := db.Open(filepath.Join(tempDir, "ingress-rbac.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	_, _ = database.ExecContext(ctx, `INSERT INTO projects (id, name) VALUES ('proj-a', 'Alpha'), ('proj-b', 'Beta')`)
	_, _ = database.ExecContext(ctx, `INSERT INTO services (id, project_id, name, type) VALUES ('svc-a1', 'proj-a', 'alpha-web', 'container'), ('svc-b1', 'proj-b', 'beta-api', 'container')`)

	reconciler := NewReconciler("http://127.0.0.1:2019", filepath.Join(tempDir, "Caddyfile"))
	reconciler.SetServiceResolver(func(ctx context.Context, idOrName string) (*ServiceMeta, error) {
		switch idOrName {
		case "svc-a1":
			return &ServiceMeta{ID: "svc-a1", Name: "alpha-web", ProjectID: "proj-a"}, nil
		case "svc-b1", "beta-api":
			return &ServiceMeta{ID: "svc-b1", Name: "beta-api", ProjectID: "proj-b"}, nil
		}
		return nil, nil
	})
	svc := NewService(newFakeRepo(), reconciler)
	t.Cleanup(svc.WaitForReconcile)

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	_, adminTok, _ := authSvc.SetupAdmin(ctx, "Admin", "admin@gopod.local", "adminpass123")
	ac := auth.NewAccessChecker(database.DB)
	member, err := ac.CreateManagedUser(ctx, auth.CreateUserRequest{
		Name:     "DomDev",
		Email:    "dom@gopod.local",
		Password: "devpassword123",
		Role:     "member",
		Permissions: &auth.UserPermissions{
			CanManageDomains: true,
		},
		ProjectScopes: []auth.ProjectScope{{ProjectID: "proj-a", ServiceIDs: []string{"svc-a1"}}},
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

	post := func(tok, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/domains", bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+tok)
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, r)
		return rr
	}

	for _, body := range []string{
		`{"hostname":"hijack.localhost","projectId":"proj-a","serviceId":"svc-a1","containerPort":8085,"targetContainer":"gopod"}`,
		`{"hostname":"hijack2.localhost","projectId":"proj-a","serviceId":"svc-a1","containerPort":80,"targetContainer":"127.0.0.1"}`,
		`{"hostname":"hijack3.localhost","projectId":"proj-a","serviceId":"svc-a1","containerPort":80,"targetContainer":"beta-api"}`,
	} {
		if rr := post(memberTok, body); rr.Code != http.StatusForbidden {
			t.Fatalf("non-admin targetContainer hijack got %d, want 403 (%s) body=%s", rr.Code, rr.Body.String(), body)
		}
	}

	if rr := post(memberTok, `{"hostname":"ok.localhost","projectId":"proj-a","serviceId":"svc-a1","containerPort":8080}`); rr.Code != http.StatusCreated {
		t.Fatalf("legitimate domain create got %d, want 201 (%s)", rr.Code, rr.Body.String())
	}
	_ = adminTok
}
