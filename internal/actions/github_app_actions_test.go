package actions_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/actions"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/githubapp"
	"github.com/ijon6k/gopod/internal/projects"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func setupGitHubAppActionRegistry(t *testing.T) (*actions.Registry, *services.WorkloadService, string) {
	t.Helper()
	if err := crypto.InitMasterKey(t.TempDir()); err != nil {
		t.Fatalf("init master key: %v", err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "github_app_actions.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if _, err := database.Exec(`INSERT INTO projects (id, name) VALUES ('proj-gh', 'GitHub Demo')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	ghRepo := githubapp.NewSQLiteRepository(database.DB)
	ghSvc := githubapp.NewService(ghRepo, nil)
	ctx := context.Background()
	if err := ghRepo.Create(ctx, githubapp.GitHubApp{
		ID:             "ghapp-test",
		Name:           "demo-app",
		Slug:           "demo-app",
		AppID:          12345,
		InstallationID: 67890,
		PrivateKey:     "PRIVATE-KEY-MUST-NOT-LEAK",
		OwnerLogin:     "acme",
	}); err != nil {
		t.Fatalf("create github app: %v", err)
	}
	ws := services.NewWorkloadService(services.NewSQLiteRepository(database.DB), nil, nil)
	projSvc := projects.NewService(projects.NewSQLiteRepository(database.DB))
	reg := actions.NewRegistry(actions.Deps{
		Projects:   projSvc,
		Services:   ws,
		GitHubApps: ghSvc,
	})
	return reg, ws, "ghapp-test"
}

func executeJSON(t *testing.T, reg *actions.Registry, name string, args map[string]any) map[string]any {
	t.Helper()
	admin := &auth.User{ID: "usr-admin", Email: "admin@example.com", Role: "admin"}
	caller := actions.Caller{User: admin, Source: "mcp"}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	resAny, err := reg.Execute(context.Background(), caller, name, raw)
	if err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	b, err := json.Marshal(resAny)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return out
}

func TestServicesCreateUpdateGitHubAppCompose(t *testing.T) {
	reg, ws, appID := setupGitHubAppActionRegistry(t)
	created := executeJSON(t, reg, "services_create", map[string]any{
		"projectId":   "proj-gh",
		"name":        "private-compose",
		"type":        "compose",
		"githubAppId": appID,
		"githubOwner": "acme",
		"githubRepo":  "private-compose",
		"branch":      "release",
		"composePath": "deploy/compose.yaml",
	})
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("expected created service id, got %#v", created)
	}
	svc, err := ws.GetService(context.Background(), id)
	if err != nil || svc == nil {
		t.Fatalf("get created service: %v", err)
	}
	if svc.SourceType != "git" {
		t.Fatalf("expected sourceType git for GitHub App compose, got %q", svc.SourceType)
	}
	wantURL := "https://github.com/acme/private-compose.git"
	if svc.Source != wantURL || svc.GitRepo != wantURL {
		t.Fatalf("expected source/gitRepo %q, got source=%q gitRepo=%q", wantURL, svc.Source, svc.GitRepo)
	}
	if svc.GithubAppID != appID || svc.GithubOwner != "acme" || svc.GithubRepo != "private-compose" {
		t.Fatalf("github app fields not persisted: %#v", svc)
	}
	if svc.Branch != "release" || svc.GitBranch != "release" || svc.ComposePath != "deploy/compose.yaml" {
		t.Fatalf("branch/composePath mismatch: branch=%q gitBranch=%q composePath=%q", svc.Branch, svc.GitBranch, svc.ComposePath)
	}

	updated := executeJSON(t, reg, "services_update", map[string]any{
		"serviceId":   id,
		"githubOwner": "acme",
		"githubRepo":  "other-compose",
		"gitBranch":   "main",
		"composePath": "infra/compose.yml",
	})
	if updated["id"] != id {
		t.Fatalf("expected update to return same id, got %#v", updated)
	}
	svc, err = ws.GetService(context.Background(), id)
	if err != nil || svc == nil {
		t.Fatalf("get updated service: %v", err)
	}
	wantURL = "https://github.com/acme/other-compose.git"
	if svc.Source != wantURL || svc.GitRepo != wantURL || svc.GithubRepo != "other-compose" {
		t.Fatalf("expected repo URL rebuilt from githubOwner/githubRepo, got source=%q gitRepo=%q repo=%q", svc.Source, svc.GitRepo, svc.GithubRepo)
	}
	if svc.Branch != "main" || svc.GitBranch != "main" || svc.ComposePath != "infra/compose.yml" {
		t.Fatalf("branch/composePath not updated: branch=%q gitBranch=%q composePath=%q", svc.Branch, svc.GitBranch, svc.ComposePath)
	}
	if svc.SourceType != "git" {
		t.Fatalf("expected sourceType remain git, got %q", svc.SourceType)
	}
}

func TestRepoReadAppsModeMetadataOnly(t *testing.T) {
	reg, _, _ := setupGitHubAppActionRegistry(t)
	res := executeJSON(t, reg, "repo_read", map[string]any{"mode": "apps"})
	apps, ok := res["apps"].([]any)
	if !ok || len(apps) != 1 {
		t.Fatalf("expected one github app, got %#v", res)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "PRIVATE-KEY-MUST-NOT-LEAK") {
		t.Fatalf("private key leaked in repo_read apps output: %s", b)
	}
	app := apps[0].(map[string]any)
	if app["id"] != "ghapp-test" || app["connected"] != true {
		t.Fatalf("unexpected app metadata: %#v", app)
	}
}
