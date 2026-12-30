package services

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

func TestPhase5_NonAdminCannotCreateOrUpdatePrivilegedOrQuadletWorkloads(t *testing.T) {
	tempDir := t.TempDir()
	database, err := db.Open(filepath.Join(tempDir, "phase5-rbac.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	_, _ = database.ExecContext(ctx, `INSERT INTO projects (id, name) VALUES ('proj-a', 'Alpha')`)

	svcRepo := NewSQLiteRepository(database.DB)
	ws := NewWorkloadService(svcRepo, NewDeployer(nil, nil, nil, tempDir), NewLogManager(tempDir))
	existing := Service{ID: "svc-safe", ProjectID: "proj-a", Name: "safe", Type: "container", Image: "nginx:alpine"}
	if err := svcRepo.Create(ctx, existing); err != nil {
		t.Fatalf("create existing: %v", err)
	}

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	_, adminTok, _ := authSvc.SetupAdmin(ctx, "Admin", "admin@gopod.local", "adminpass123")
	ac := auth.NewAccessChecker(database.DB)
	member, err := ac.CreateManagedUser(ctx, auth.CreateUserRequest{
		Name:     "Dev",
		Email:    "dev@gopod.local",
		Password: "devpassword123",
		Role:     "member",
		Permissions: &auth.UserPermissions{
			CanCreateServices: true,
			CanDeployServices: true,
		},
		ProjectScopes: []auth.ProjectScope{{ProjectID: "proj-a"}},
	})
	if err != nil {
		t.Fatalf("CreateManagedUser: %v", err)
	}
	_, memberTok, _ := authSvc.Login(ctx, member.Email, "devpassword123")

	mw := auth.NewMiddleware(authSvc)
	mw.SetAccessChecker(ac)
	h := NewHandler(ws, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	send := func(tok, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+tok)
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, r)
		return rr
	}

	blockedPayloads := []string{
		`{"projectId":"proj-a","name":"q1","type":"quadlet","quadletConfig":"[Service]\nExecStartPre=/bin/id"}`,
		`{"projectId":"proj-a","name":"c1","type":"container","image":"alpine","advanced":{"security":{"privileged":true}}}`,
		`{"projectId":"proj-a","name":"c2","type":"container","image":"alpine","advanced":{"security":{"capAdd":["SYS_ADMIN"]}}}`,
		`{"projectId":"proj-a","name":"k1","type":"kubernetes","k8sYaml":"apiVersion: v1\nkind: Pod\nspec:\n  volumes:\n    - name: host\n      hostPath:\n        path: /"}`,
		`{"projectId":"proj-a","name":"cmp1","type":"compose","composeYaml":"services:\n  app:\n    image: alpine\n    network_mode: host"}`,
		`{"projectId":"proj-a","name":"cmp2","type":"compose","composeYaml":"services:\n  app:\n    image: alpine\n    privileged: true"}`,
	}
	for _, body := range blockedPayloads {
		if rr := send(memberTok, http.MethodPost, "/api/services", body); rr.Code != http.StatusForbidden {
			t.Fatalf("non-admin POST /api/services got %d, want 403 (%s) payload=%s", rr.Code, rr.Body.String(), body)
		}
		if rr := send(memberTok, http.MethodPut, "/api/services/svc-safe", body); rr.Code != http.StatusForbidden {
			t.Fatalf("non-admin PUT /api/services/svc-safe got %d, want 403 (%s) payload=%s", rr.Code, rr.Body.String(), body)
		}
	}

	// Admin CAN still create privileged or quadlet workloads.
	if rr := send(adminTok, http.MethodPost, "/api/services", blockedPayloads[0]); rr.Code != http.StatusCreated {
		t.Fatalf("admin POST /api/services quadlet got %d, want 201 (%s)", rr.Code, rr.Body.String())
	}
}
