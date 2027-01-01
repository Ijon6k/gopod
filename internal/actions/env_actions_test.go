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
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func TestEnvSetRawContentDryRunAndFileListing(t *testing.T) {
	if err := crypto.InitMasterKey(t.TempDir()); err != nil {
		t.Fatalf("init master key: %v", err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "env.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO projects (id, name) VALUES ('proj-1', 'Demo')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	repo := services.NewSQLiteRepository(database.DB)
	ws := services.NewWorkloadService(repo, nil, nil)
	ctx := context.Background()
	svc, err := ws.CreateService(ctx, services.Service{
		ID:        "svc-env",
		ProjectID: "proj-1",
		Name:      "env-demo",
		Type:      "compose",
		EnvVars:   []services.EnvVar{{Key: "EXISTING", Value: "1"}},
		EnvRaw:    "# existing\nEXISTING=1\n",
	})
	if err != nil {
		t.Fatalf("create service: %v", err)
	}
	reg := actions.NewRegistry(actions.Deps{Services: ws})
	caller := actions.Caller{User: &auth.User{ID: "u-admin", Email: "admin@example.com", Role: "admin"}, Source: "mcp"}

	rawContent := "# App settings\n\nEXISTING=2\nNEW_KEY=hello\nDB_PASSWORD=supersecret\n"
	payload, _ := json.Marshal(map[string]any{"serviceId": svc.ID, "rawContent": rawContent, "dryRun": true})
	resAny, err := reg.Execute(ctx, caller, "env_set", payload)
	if err != nil {
		t.Fatalf("env_set dryRun: %v", err)
	}
	res, ok := resAny.(map[string]any)
	if !ok || res["dryRun"] != true {
		t.Fatalf("expected dryRun response, got %#v", resAny)
	}
	diff, _ := res["diff"].(map[string][]string)
	if len(diff["changed"]) != 1 || diff["changed"][0] != "EXISTING" {
		t.Fatalf("unexpected dryRun changed diff: %+v", diff)
	}
	if len(diff["added"]) != 2 || strings.Join(diff["added"], ",") != "NEW_KEY,DB_PASSWORD" {
		t.Fatalf("unexpected dryRun added diff: %+v", diff)
	}
	stored, _ := ws.GetService(ctx, svc.ID)
	if stored.EnvRaw != "# existing\nEXISTING=1\n" {
		t.Fatalf("dryRun must not persist env raw: %q", stored.EnvRaw)
	}

	resAny, err = reg.Execute(ctx, caller, "env_set", payload)
	if err != nil {
		t.Fatalf("env_set rawContent (dryRun should still not save): %v", err)
	}
	_ = resAny
	payload, _ = json.Marshal(map[string]any{"serviceId": svc.ID, "rawContent": rawContent})
	if _, err := reg.Execute(ctx, caller, "env_set", payload); err != nil {
		t.Fatalf("env_set rawContent save: %v", err)
	}
	stored, _ = ws.GetService(ctx, svc.ID)
	if stored.EnvRaw != rawContent {
		t.Fatalf("raw content not persisted verbatim: %q", stored.EnvRaw)
	}
	if len(stored.EnvVars) != 3 || stored.EnvVars[0].Key != "EXISTING" || stored.EnvVars[0].Value != "2" {
		t.Fatalf("unexpected parsed env vars: %+v", stored.EnvVars)
	}
	if !stored.EnvVars[2].Secret {
		t.Fatalf("DB_PASSWORD should be marked secret: %+v", stored.EnvVars[2])
	}

	listPayload := json.RawMessage(`{"serviceId":"svc-env","format":"file"}`)
	listAny, err := reg.Execute(ctx, caller, "env_list", listPayload)
	if err != nil {
		t.Fatalf("env_list file: %v", err)
	}
	listed, _ := listAny.(map[string]any)
	content, _ := listed["content"].(string)
	if !strings.Contains(content, "# App settings") || !strings.Contains(content, "NEW_KEY=hello") || !strings.Contains(content, "DB_PASSWORD=••••••") {
		t.Fatalf("unexpected masked env file output: %q", content)
	}
	if strings.Contains(content, "supersecret") {
		t.Fatalf("secret leaked from env_list file: %q", content)
	}
}
