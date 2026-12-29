package runtime

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/podman"
)

func TestPhase5_RuntimeRBACBlocksControlPlaneAndForeignContainers(t *testing.T) {
	tempDir := t.TempDir()
	database, err := db.Open(filepath.Join(tempDir, "runtime-rbac.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	_, _ = database.DB.ExecContext(ctx, `INSERT INTO projects (id, name) VALUES ('proj-a', 'Alpha'), ('proj-b', 'Beta')`)
	_, _ = database.DB.ExecContext(ctx, `INSERT INTO services (id, project_id, name, type) VALUES ('svc-a1', 'proj-a', 'alpha-web', 'container'), ('svc-b1', 'proj-b', 'beta-api', 'container')`)

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	_, _, _ = authSvc.SetupAdmin(ctx, "Admin", "admin@gopod.local", "adminpass123")
	ac := auth.NewAccessChecker(database.DB)

	member, err := ac.CreateManagedUser(ctx, auth.CreateUserRequest{
		Name:     "Ops",
		Email:    "ops@gopod.local",
		Password: "opspassword123",
		Role:     "member",
		Permissions: &auth.UserPermissions{
			CanControlRuntime: true,
		},
		ProjectScopes: []auth.ProjectScope{
			{ProjectID: "proj-a", ServiceIDs: []string{"svc-a1"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateManagedUser: %v", err)
	}
	_, memberTok, _ := authSvc.Login(ctx, member.Email, "opspassword123")

	sockPath := filepath.Join(tempDir, "podman.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Libpod-Api-Version", "5.0.0")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			_, _ = w.Write([]byte("OK"))
		case strings.Contains(r.URL.Path, "/containers/json"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"Id":     "ctrl1234567890",
					"Names":  []string{"/gopod"},
					"State":  "running",
					"Labels": map[string]string{},
				},
				{
					"Id":     "beta1234567890",
					"Names":  []string{"/svc-b1"},
					"State":  "running",
					"Labels": map[string]string{"io.gopod.project": "proj-b", "io.gopod.service": "svc-b1"},
				},
				{
					"Id":     "alpha123456789",
					"Names":  []string{"/svc-a1"},
					"State":  "running",
					"Labels": map[string]string{"io.gopod.project": "proj-a", "io.gopod.service": "svc-a1"},
				},
			})
		case strings.Contains(r.URL.Path, "/pods/json"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"Id":     "podbeta1234567",
					"Name":   "pod_svc-b-pod",
					"Status": "Running",
					"Labels": map[string]string{"io.gopod.project": "proj-b", "io.gopod.service": "svc-b-pod"},
				},
			})
		case strings.Contains(r.URL.Path, "/containers/ctrl1234567890/json"):
			_ = json.NewEncoder(w).Encode(map[string]any{"State": map[string]any{"Status": "running", "Running": true}, "Config": map[string]any{"Labels": map[string]string{}}})
		case strings.Contains(r.URL.Path, "/containers/") && strings.HasSuffix(r.URL.Path, "/stop"):
			w.WriteHeader(http.StatusNoContent)
		case strings.Contains(r.URL.Path, "/pods/") && strings.HasSuffix(r.URL.Path, "/stop"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); _ = ln.Close() })

	mw := auth.NewMiddleware(authSvc)
	mw.SetAccessChecker(ac)
	h := NewHandler(NewService(podman.NewClient(sockPath)), mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	req := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+memberTok)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, r)
		return rr
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/containers/gopod/terminal-ticket"},
		{http.MethodPost, "/api/containers/ctrl1234567890/terminal-ticket"},
		{http.MethodPost, "/api/containers/gopod/stop"},
		{http.MethodPost, "/api/containers/svc-b1/stop"},
		{http.MethodPost, "/api/pods/pod_svc-b-pod/stop"},
		{http.MethodPost, "/api/pods/pod_gopod/stop"},
	} {
		if rr := req(tc.method, tc.path); rr.Code != http.StatusForbidden {
			t.Fatalf("%s %s got %d, want 403 (%s)", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}

	// Own project container IS permitted.
	if rr := req(http.MethodPost, "/api/containers/svc-a1/terminal-ticket"); rr.Code != http.StatusOK {
		t.Fatalf("own container terminal-ticket got %d, want 200 (%s)", rr.Code, rr.Body.String())
	}
	if rr := req(http.MethodPost, "/api/containers/svc-a1/stop"); rr.Code != http.StatusOK {
		t.Fatalf("own container stop got %d, want 200 (%s)", rr.Code, rr.Body.String())
	}
}
