package actions_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/actions"
	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/projects"
)

func TestRegistryToolCountNoShellAndPresetFiltering(t *testing.T) {
	reg := actions.NewRegistry(actions.Deps{})
	all := reg.All()
	if len(all) != 61 {
		t.Fatalf("expected 61 registered tools, got %d", len(all))
	}
	for _, a := range all {
		lower := strings.ToLower(a.Name)
		if strings.Contains(lower, "exec_bash") || strings.Contains(lower, "shell") {
			t.Fatalf("forbidden arbitrary shell tool found: %s", a.Name)
		}
	}

	admin := &auth.User{ID: "usr_1", Email: "admin@example.com", Role: "admin"}

	obsPerms, _ := auth.PresetPermissions(auth.TokenPresetObserver)
	obsCaller := actions.Caller{User: admin, Token: &auth.APIToken{Name: "obs", Permissions: obsPerms}}
	obsTools := reg.ListForCaller(obsCaller)
	for _, a := range obsTools {
		if a.RiskLevel != actions.RiskRead || a.Name == "env_reveal" {
			t.Fatalf("observer should not see mutating or secret-reveal tool %q", a.Name)
		}
	}

	sysPerms, _ := auth.PresetPermissions(auth.TokenPresetSysadmin)
	sysCaller := actions.Caller{User: admin, Token: &auth.APIToken{Name: "sys", Permissions: sysPerms}}
	sysTools := reg.ListForCaller(sysCaller)
	if len(sysTools) != 58 {
		t.Fatalf("sysadmin default should see 58 tools (all except env_reveal, container_exec, and services_schedules), got %d", len(sysTools))
	}
	for _, a := range sysTools {
		if a.Name == "env_reveal" || a.Name == "container_exec" || a.Name == "services_schedules" {
			t.Fatalf("sysadmin default must NOT expose %s", a.Name)
		}
	}
}

func TestExecuteEnforcesPermissionsScopeRedactionAndAudit(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "actions.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	projSvc := projects.NewService(projects.NewSQLiteRepository(database.DB))
	auditSvc := audit.NewService(audit.NewSQLiteRepository(database.DB))
	reg := actions.NewRegistry(actions.Deps{
		Projects: projSvc,
		Audit:    auditSvc,
		Version:  "test-0.2",
	})

	admin := &auth.User{ID: "usr_1", Email: "admin@example.com", Role: "admin"}
	obsPerms, _ := auth.PresetPermissions(auth.TokenPresetObserver)
	obsCaller := actions.Caller{
		User:   admin,
		Token:  &auth.APIToken{ID: "tok_1", Name: "observer-ci", Permissions: obsPerms},
		IP:     "127.0.0.1",
		Source: "mcp",
	}

	// Observer denied on projects_create.
	if _, err := reg.Execute(context.Background(), obsCaller, "projects_create", json.RawMessage(`{"name":"Demo"}`)); !errors.Is(err, actions.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for observer projects_create, got %v", err)
	}

	// Project-scoped token denied on cluster-wide runtime_action and audit_query.
	opPerms, _ := auth.PresetPermissions(auth.TokenPresetOperator)
	scopedCaller := actions.Caller{
		User:   admin,
		Token:  &auth.APIToken{ID: "tok_2", Name: "scoped-op", Permissions: opPerms, ProjectScope: "proj-a"},
		IP:     "127.0.0.1",
		Source: "cli",
	}
	if _, err := reg.Execute(context.Background(), scopedCaller, "runtime_action", json.RawMessage(`{"kind":"container","id":"c1","action":"stop"}`)); !errors.Is(err, actions.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for project-scoped runtime_action, got %v", err)
	}
	if _, err := reg.Execute(context.Background(), scopedCaller, "audit_query", json.RawMessage(`{"source":"audit"}`)); !errors.Is(err, actions.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for project-scoped audit_query, got %v", err)
	}

	// Redaction check.
	redactedArgs := actions.RedactArgsJSON(json.RawMessage(`{"serviceId":"svc-1","vars":[{"key":"DB_PASS","value":"super-secret-123","secret":true}],"token":"gp_0123456789abcdef0123456789abcdef"}`))
	if strings.Contains(redactedArgs, "super-secret-123") || strings.Contains(redactedArgs, "gp_0123456789abcdef") {
		t.Fatalf("expected secrets redacted from args, got %s", redactedArgs)
	}

	redactedLogs := actions.RedactText("Bearer gp_0123456789abcdef0123456789abcdef DB_PASSWORD=mysecretvalue", []string{"customSecret999"})
	if strings.Contains(redactedLogs, "gp_0123456789abcdef") || strings.Contains(redactedLogs, "mysecretvalue") {
		t.Fatalf("expected secrets redacted from log text, got %s", redactedLogs)
	}

	// Audit log captured the denied call.
	entries, err := auditSvc.List(context.Background(), "", 10)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected audit entries recorded, got %+v (err=%v)", entries, err)
	}
}
