package services

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/credentials"
	"github.com/ijon6k/gopod/internal/db"
)

type fakeComposeGitTokenProvider struct {
	tok string
}

func (f fakeComposeGitTokenProvider) GetGitToken(context.Context, string) (*credentials.GitToken, error) {
	return &credentials.GitToken{
		ID:       "cred-1",
		Name:     "ci-pat",
		Provider: "github",
		Username: "x-access-token",
		Token:    f.tok,
	}, nil
}

// initTestBareGitRepo creates a bare git repo on disk with a single commit on "main"
// containing the supplied relative files, ready for HTTP dumb clone via httptest.
func initTestBareGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not installed")
	}

	workDir := t.TempDir()
	bareDir := filepath.Join(t.TempDir(), "stack.git")

	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	run(t.TempDir(), "init", "--bare", bareDir)
	run(workDir, "init", "-b", "main")
	for rel, content := range files {
		dst := filepath.Join(workDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dst, err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
	run(workDir, "add", ".")
	run(workDir, "commit", "-m", "feat: add compose stack")
	run(workDir, "push", bareDir, "main")
	run(bareDir, "symbolic-ref", "HEAD", "refs/heads/main")
	run(bareDir, "update-server-info")
	return bareDir
}

func TestSyncComposeFromGitAuthenticatedCustomPathAndRBAC(t *testing.T) {
	const secretToken = "ghs_supersecretcompose123"
	composeContent := `services:
  web:
    build: ./web
    ports:
      - "8080:80"
    volumes:
      - ./data:/usr/share/nginx/html
  db:
    image: postgres:16-alpine
`
	unsafeCompose := `services:
  pwn:
    image: alpine
    privileged: true
    network_mode: host
`
	bareDir := initTestBareGitRepo(t, map[string]string{
		"deploy/compose.prod.yml": composeContent,
		"deploy/unsafe.yml":       unsafeCompose,
		"deploy/web/Dockerfile":   "FROM nginx:alpine\n",
	})

	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git binary not installed")
	}
	bareParent := filepath.Dir(bareDir)
	bareName := filepath.Base(bareDir)
	gitHandler := &cgi.Handler{
		Path: gitBin,
		Args: []string{"http-backend"},
		Env: []string{
			"GIT_PROJECT_ROOT=" + bareParent,
			"GIT_HTTP_EXPORT_ALL=1",
		},
	}

	var authSeen bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+secretToken))
		if r.Header.Get("Authorization") != wantAuth {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		authSeen = true
		gitHandler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	t.Setenv("GIT_SSL_NO_VERIFY", "true")

	tempDB := filepath.Join(t.TempDir(), "compose_git.db")
	database, err := db.Open(tempDB)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	if _, err := database.Exec(`INSERT INTO projects (id, name) VALUES ('proj-gc', 'Git Compose')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}

	repo := NewSQLiteRepository(database.DB)
	d := NewDeployer(nil, nil, NewLogManager(t.TempDir()), t.TempDir())
	d.SetGitTokenProvider(fakeComposeGitTokenProvider{tok: secretToken})
	ws := NewWorkloadService(repo, d, d.LogManager())

	svc := Service{
		ID:              "svc-gc-1",
		ProjectID:       "proj-gc",
		Name:            "my-stack",
		Type:            "compose",
		SourceType:      "git",
		Source:          srv.URL + "/" + bareName,
		Branch:          "main",
		ComposePath:     "deploy/compose.prod.yml",
		GitCredentialID: "cred-1",
	}
	created, err := ws.CreateService(ctx, svc)
	if err != nil {
		t.Fatalf("CreateService: %v", err)
	}
	if created.ComposePath != filepath.Join("deploy", "compose.prod.yml") {
		t.Fatalf("unexpected ComposePath %q", created.ComposePath)
	}

	// Sync should clone over authenticated HTTPS (--depth 1), extract compose YAML, and persist it cleanly.
	synced, err := ws.SyncComposeFromGit(ctx, created.ID)
	if err != nil {
		t.Fatalf("SyncComposeFromGit: %v", err)
	}
	if !authSeen {
		t.Fatalf("expected authenticated git clone via GIT_ASKPASS")
	}
	if !strings.Contains(synced.ComposeYaml, "postgres:16-alpine") || !strings.Contains(synced.ComposeYaml, "build: ./web") {
		t.Fatalf("expected synced ComposeYaml to contain stack services, got:\n%s", synced.ComposeYaml)
	}

	// Verify non-admin policy enforcement blocks unsafe directives inside Git Compose manifests.
	synced.RestrictPrivileged = true
	synced.ComposePath = "deploy/unsafe.yml"
	if err := repo.Update(ctx, *synced); err != nil {
		t.Fatalf("repo update: %v", err)
	}
	if _, err := ws.SyncComposeFromGit(ctx, synced.ID); err == nil || !strings.Contains(err.Error(), "non-admin policy violation") {
		t.Fatalf("expected non-admin policy rejection on unsafe git compose, got %v", err)
	}
}

func TestRollbackIDORAndPrivilegeEscalationBlocked(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "rollback.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	repo := NewSQLiteRepository(database.DB)
	svcMgr := NewWorkloadService(repo, nil, NewLogManager(t.TempDir()))
	ctx := context.Background()

	svcA := Service{
		ID: "svc-a", ProjectID: "proj-a", Name: "alpha", Type: "container",
		Image: "alpine:latest", RestrictPrivileged: true,
	}
	svcB := Service{
		ID: "svc-b", ProjectID: "proj-b", Name: "beta", Type: "container",
		Image: "alpine:latest",
		Advanced: func() *ServiceAdvancedConfig {
			cfg := &ServiceAdvancedConfig{}
			cfg.Security.Privileged = true
			return cfg
		}(),
	}
	_ = repo.Create(ctx, svcA)
	_ = repo.Create(ctx, svcB)
	_ = repo.CreateDeployment(ctx, Deployment{
		ID: "dep-foreign", ProjectID: "proj-b", ServiceID: "svc-b",
		Status: "success", ConfigSnapshot: `{"id":"svc-b","image":"busybox","advanced":{"security":{"privileged":true}}}`,
	})
	_ = repo.CreateDeployment(ctx, Deployment{
		ID: "dep-priv-own", ProjectID: "proj-a", ServiceID: "svc-a",
		Status: "success", ConfigSnapshot: `{"id":"svc-a","image":"busybox","advanced":{"security":{"privileged":true}}}`,
	})

	if _, err := svcMgr.StartDeploy(ctx, "svc-a", "rollback", "", "", "dep-foreign"); err == nil {
		t.Fatal("expected cross-service rollback IDOR to be rejected")
	}
	if _, err := svcMgr.StartDeploy(ctx, "svc-a", "rollback", "", "", "dep-priv-own"); err == nil {
		t.Fatal("expected privileged rollback on restricted non-admin service to be rejected")
	}
	if _, err := svcMgr.StartDeploy(ctx, "svc-a", "manual", "", "alpine;rm -rf /"); err == nil {
		t.Fatal("expected unsafe imageOverride in StartDeploy to be rejected")
	}
}
