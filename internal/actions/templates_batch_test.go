package actions_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/actions"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/projects"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/templates"
)

func setupTemplatesAndBatchEnv(t *testing.T) (*actions.Registry, *templates.Store, *projects.Service, *services.WorkloadService, *auth.User, auth.UserPermissions, auth.UserPermissions) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "actions-tpl-batch.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	projSvc := projects.NewService(projects.NewSQLiteRepository(database.DB))
	svcSvc := services.NewWorkloadService(services.NewSQLiteRepository(database.DB), nil, nil)
	tplStore := templates.NewStore(database.DB)
	if err := tplStore.SeedBuiltins(context.Background()); err != nil {
		t.Fatalf("seed builtins: %v", err)
	}
	reg := actions.NewRegistry(actions.Deps{
		Projects:  projSvc,
		Services:  svcSvc,
		Templates: tplStore,
		Access:    auth.NewAccessChecker(database.DB),
	})
	admin := &auth.User{ID: "usr_admin", Email: "admin@example.com", Role: "admin"}
	opPerms, _ := auth.PresetPermissions(auth.TokenPresetOperator)
	sysPerms, _ := auth.PresetPermissions(auth.TokenPresetSysadmin)
	return reg, tplStore, projSvc, svcSvc, admin, opPerms, sysPerms
}

func TestTemplatesBrowseAndManageSecurityAndDeploy(t *testing.T) {
	reg, tplStore, projSvc, _, admin, opPerms, sysPerms := setupTemplatesAndBatchEnv(t)
	ctx := context.Background()

	// Compact list must omit compose YAML to save tokens.
	adminSession := actions.Caller{User: admin, Source: "api"}
	listRes, err := reg.Execute(ctx, adminSession, "templates_browse", json.RawMessage(`{"action":"list","limit":5}`))
	if err != nil {
		t.Fatalf("templates_browse list: %v", err)
	}
	listMap := listRes.(map[string]any)
	summaries := listMap["templates"].([]map[string]any)
	if len(summaries) == 0 || len(summaries) > 5 {
		t.Fatalf("unexpected summaries len=%d", len(summaries))
	}
	if _, hasCompose := summaries[0]["compose"]; hasCompose {
		t.Fatal("templates_browse list must omit compose YAML")
	}
	builtinID := summaries[0]["id"].(string)

	// get returns full template including compose YAML.
	getRes, err := reg.Execute(ctx, adminSession, "templates_browse", json.RawMessage(`{"action":"get","templateId":"`+builtinID+`"}`))
	if err != nil {
		t.Fatalf("templates_browse get: %v", err)
	}
	if getRes.(*templates.Template).Compose == "" {
		t.Fatal("templates_browse get must include compose YAML")
	}

	// Custom template lifecycle & permission boundaries.
	custom, err := tplStore.Save(ctx, templates.Template{
		Name:    "Echo Demo",
		Origin:  "demo-origin",
		Source:  "custom",
		Compose: "services:\n  app:\n    image: nginx:alpine\n",
	})
	if err != nil {
		t.Fatalf("save custom: %v", err)
	}

	opTokenCaller := actions.Caller{User: admin, Token: &auth.APIToken{Name: "op", Permissions: opPerms}, Source: "mcp"}
	sysTokenCaller := actions.Caller{User: admin, Token: &auth.APIToken{Name: "sys", Permissions: sysPerms}, Source: "mcp"}

	// Operator token cannot delete custom or clear builtins.
	if _, err := reg.Execute(ctx, opTokenCaller, "templates_manage", json.RawMessage(`{"action":"delete","templateId":"`+custom.ID+`"}`)); !errors.Is(err, actions.ErrForbidden) {
		t.Fatalf("operator delete custom expected forbidden, got %v", err)
	}
	// Sysadmin API token still cannot delete/clear built-ins.
	if _, err := reg.Execute(ctx, sysTokenCaller, "templates_manage", json.RawMessage(`{"action":"clear_builtins"}`)); !errors.Is(err, actions.ErrForbidden) {
		t.Fatalf("sysadmin token clear_builtins expected forbidden, got %v", err)
	}
	if _, err := reg.Execute(ctx, sysTokenCaller, "templates_manage", json.RawMessage(`{"action":"delete","templateId":"`+builtinID+`"}`)); !errors.Is(err, actions.ErrForbidden) {
		t.Fatalf("sysadmin token delete builtin expected forbidden, got %v", err)
	}

	// Deploy custom template without triggering deployNow.
	proj, err := projSvc.CreateProject(ctx, projects.CreateProjectInput{Name: "Lab"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	depRes, err := reg.Execute(ctx, adminSession, "templates_manage", json.RawMessage(`{"action":"deploy","templateId":"`+custom.ID+`","projectId":"`+proj.ID+`","name":"my-echo","deployNow":false}`))
	if err != nil {
		t.Fatalf("templates_manage deploy: %v", err)
	}
	depMap := depRes.(map[string]any)
	if depMap["name"] != "my-echo" || depMap["projectId"] != proj.ID {
		t.Fatalf("unexpected deploy result: %#v", depMap)
	}

	// Sysadmin token can delete custom template.
	if _, err := reg.Execute(ctx, sysTokenCaller, "templates_manage", json.RawMessage(`{"action":"delete","templateId":"`+custom.ID+`"}`)); err != nil {
		t.Fatalf("sysadmin token delete custom failed: %v", err)
	}
}

func TestClusterOverviewAndBatchActions(t *testing.T) {
	reg, _, projSvc, svcSvc, admin, _, _ := setupTemplatesAndBatchEnv(t)
	ctx := context.Background()
	adminCaller := actions.Caller{User: admin, Source: "mcp"}

	proj, err := projSvc.CreateProject(ctx, projects.CreateProjectInput{Name: "Apps"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	s1, err := svcSvc.CreateService(ctx, services.Service{
		ProjectID: proj.ID,
		Name:      "api",
		Type:      "image",
		Image:     "nginx:alpine",
	})
	if err != nil {
		t.Fatalf("create s1: %v", err)
	}

	overview, err := reg.Execute(ctx, adminCaller, "cluster_overview", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("cluster_overview: %v", err)
	}
	ovMap := overview.(map[string]any)
	counts := ovMap["counts"].(map[string]int)
	if counts["projects"] != 1 || counts["services"] != 1 {
		t.Fatalf("unexpected counts: %#v", counts)
	}

	inspectRes, err := reg.Execute(ctx, adminCaller, "batch_service_inspect", json.RawMessage(`{"projectId":"`+proj.ID+`","include":["status","domains"]}`))
	if err != nil {
		t.Fatalf("batch_service_inspect: %v", err)
	}
	if inspectRes.(map[string]any)["count"] != 1 {
		t.Fatalf("expected 1 inspected service, got %#v", inspectRes)
	}

	dryRes, err := reg.Execute(ctx, adminCaller, "batch_service_lifecycle", json.RawMessage(`{"action":"restart","serviceIds":["`+s1.ID+`"],"dryRun":true}`))
	if err != nil {
		t.Fatalf("batch_service_lifecycle dryRun: %v", err)
	}
	raw, _ := json.Marshal(dryRes)
	if !strings.Contains(string(raw), `"dryRun":true`) || !strings.Contains(string(raw), s1.ID) {
		t.Fatalf("unexpected dryRun payload: %s", string(raw))
	}
}
