package services

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
)

func TestPhase5_StaticBuildRejectsSymlinksAndEscapes(t *testing.T) {
	root := t.TempDir()
	secretFile := filepath.Join(t.TempDir(), "master.key")
	if err := os.WriteFile(secretFile, []byte("super-secret-key"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	pubDir := filepath.Join(root, "dist")
	if err := os.MkdirAll(pubDir, 0o755); err != nil {
		t.Fatalf("mkdir dist: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pubDir, "index.html"), []byte("<h1>ok</h1>"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	if err := os.Symlink(secretFile, filepath.Join(pubDir, "leak.txt")); err != nil {
		t.Fatalf("symlink file: %v", err)
	}

	dst := t.TempDir()
	if err := copyDirContents(pubDir, dst); err == nil {
		t.Fatalf("expected copyDirContents to reject symlink in static publish directory")
	}

	escapeDir := filepath.Join(root, "escape-dist")
	if err := os.Symlink(filepath.Dir(secretFile), escapeDir); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}
	if _, err := resolvePublishDir(root, "escape-dist"); err == nil {
		t.Fatalf("expected resolvePublishDir to reject directory symlink escaping build context")
	}
}

func TestPhase5_PodMemberDirectivesEscapeAndKeepBindMountAnd0600(t *testing.T) {
	adv := &ServiceAdvancedConfig{}
	adv.Storage.Volumes = []VolumeMountConfig{
		{Source: "/data/postgres", Target: "/var/lib/postgresql/data"},
		{Source: "pg_data", Target: "/var/lib/pg2"},
	}
	member := Service{
		ID:        "svc-mem-1",
		ProjectID: "proj-1",
		Name:      "api",
		Image:     "postgres:16",
		EnvVars: []EnvVar{
			{Key: "API_SECRET", Value: "val\"with\nExecStart=/bin/evil"},
		},
		Advanced: adv,
	}

	extra := podMemberExtraDirectives(member)
	if strings.Contains(extra, "\nExecStart=") {
		t.Fatalf("env newline injected raw INI directive:\n%s", extra)
	}
	if !strings.Contains(extra, `Volume=/data/postgres:/var/lib/postgresql/data:Z`) {
		t.Fatalf("absolute host bind mount was mangled:\n%s", extra)
	}
	if !strings.Contains(extra, `Volume=pg_data:/var/lib/pg2:Z`) {
		t.Fatalf("named volume directive missing:\n%s", extra)
	}

	dataDir := t.TempDir()
	quadletDir := t.TempDir()
	t.Setenv("QUADLET_DIR", quadletDir)
	d := NewDeployer(nil, nil, nil, dataDir)
	pod := Service{ID: "svc-pod-0600", ProjectID: "proj-1", Name: "mypod", Type: "pod"}
	d.writePodQuadletArtifacts(context.Background(), pod, "pod_svc-pod-0600", []string{"8080:80"}, nil)

	unitPath := filepath.Join(quadletDir, "pod_svc-pod-0600.pod")
	info, err := os.Stat(unitPath)
	if err != nil {
		t.Fatalf("stat unit file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected pod quadlet artifact perm 0600, got %o", perm)
	}
}

func TestPhase5_NonAdminCannotCreateOrUpdatePrivilegedOrQuadletWorkloads(t *testing.T) {
	tempDir := t.TempDir()
	database, err := db.Open(filepath.Join(tempDir, "phase5-rbac.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	_, _ = database.DB.ExecContext(ctx, `INSERT INTO projects (id, name) VALUES ('proj-a', 'Alpha')`)

	svcRepo := NewSQLiteRepository(database.DB)
	ws := NewWorkloadService(svcRepo, &Deployer{dataDir: tempDir}, NewLogManager(tempDir))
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
