package actions_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/actions"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/credentials"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/projects"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func TestProjectsUpdateAction(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "projects_update.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	projSvc := projects.NewService(projects.NewSQLiteRepository(database.DB))
	reg := actions.NewRegistry(actions.Deps{Projects: projSvc})
	admin := &auth.User{ID: "usr-admin", Email: "admin@example.com", Role: "admin"}
	caller := actions.Caller{User: admin, Source: "mcp"}
	ctx := context.Background()

	created, err := projSvc.CreateProject(ctx, projects.CreateProjectInput{Name: "Original"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	args, _ := json.Marshal(map[string]any{"projectId": created.ID, "name": "Renamed"})
	resAny, err := reg.Execute(ctx, caller, "projects_update", args)
	if err != nil {
		t.Fatalf("projects_update: %v", err)
	}
	res, ok := resAny.(*projects.Project)
	if !ok || res.Name != "Renamed" || res.Description != created.Description {
		t.Fatalf("unexpected projects_update result: %#v", resAny)
	}
}

func TestCredentialsManageActionMetadataOnly(t *testing.T) {
	if err := crypto.InitMasterKey(t.TempDir()); err != nil {
		t.Fatalf("init master key: %v", err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "credentials_manage.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	credSvc := credentials.NewService(credentials.NewSQLiteRepository(database.DB))
	reg := actions.NewRegistry(actions.Deps{Credentials: credSvc})
	admin := &auth.User{ID: "usr-admin", Email: "admin@example.com", Role: "admin"}
	caller := actions.Caller{User: admin, Source: "mcp"}
	ctx := context.Background()

	secretToken := "ghp_test_secret_value_123456"
	args, _ := json.Marshal(map[string]any{"action": "create", "kind": "gitToken", "name": "ci", "provider": "github", "token": secretToken})
	resAny, err := reg.Execute(ctx, caller, "credentials_manage", args)
	if err != nil {
		t.Fatalf("create git token: %v", err)
	}
	res := resAny.(map[string]any)
	id, _ := res["id"].(string)
	if id == "" || res["token"] != nil {
		t.Fatalf("expected metadata-only create response, got %#v", res)
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), secretToken) {
		t.Fatalf("token leaked in response: %s", b)
	}

	rotateToken := "ghp_rotated_secret_value_654321"
	rotArgs, _ := json.Marshal(map[string]any{"action": "rotate", "kind": "gitToken", "id": id, "token": rotateToken})
	rotAny, err := reg.Execute(ctx, caller, "credentials_manage", rotArgs)
	if err != nil {
		t.Fatalf("rotate git token: %v", err)
	}
	rot := rotAny.(map[string]any)
	newID, _ := rot["id"].(string)
	if newID == "" || newID == id || rot["name"] != "ci" {
		t.Fatalf("unexpected rotate result: %#v", rot)
	}
	if b, _ := json.Marshal(rot); strings.Contains(string(b), rotateToken) {
		t.Fatalf("rotated token leaked in response: %s", b)
	}
	if tokens, err := credSvc.ListGitTokens(ctx); err != nil || len(tokens) != 1 || tokens[0].ID != newID {
		t.Fatalf("expected old token deleted, got %+v err=%v", tokens, err)
	}

	delArgs, _ := json.Marshal(map[string]any{"action": "delete", "kind": "gitToken", "id": newID})
	if _, err := reg.Execute(ctx, caller, "credentials_manage", delArgs); err != nil {
		t.Fatalf("delete git token: %v", err)
	}
	if tokens, err := credSvc.ListGitTokens(ctx); err != nil || len(tokens) != 0 {
		t.Fatalf("expected token deleted, got %+v err=%v", tokens, err)
	}
}

func TestServiceValidateDraftAction(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "service_validate.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	ws := services.NewWorkloadService(services.NewSQLiteRepository(database.DB), nil, nil)
	reg := actions.NewRegistry(actions.Deps{Services: ws})
	admin := &auth.User{ID: "usr-admin", Email: "admin@example.com", Role: "admin"}
	caller := actions.Caller{User: admin, Source: "mcp"}
	compose := "services:\n  web:\n    image: docker.io/library/nginx:alpine\n    ports:\n      - '8080:80'\n"
	args, _ := json.Marshal(map[string]any{"type": "compose", "content": compose})
	resAny, err := reg.Execute(context.Background(), caller, "service_validate", args)
	if err != nil {
		t.Fatalf("service_validate: %v", err)
	}
	res := resAny.(map[string]any)
	if res["valid"] != true {
		t.Fatalf("expected valid compose draft, got %#v", res)
	}
}
