package schedules_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/runtime"
	"github.com/ijon6k/gopod/internal/schedules"
)

type fakeRuntime struct {
	containers []podman.ContainerItem
	execRes    runtime.ExecResult
	execErr    error
	lastArgv   []string
	lastTarget string
}

func (f *fakeRuntime) GetContainers(_ context.Context) ([]podman.ContainerItem, error) {
	return f.containers, nil
}

func (f *fakeRuntime) ExecContainer(_ context.Context, container string, argv []string, _ time.Duration, _ int) (runtime.ExecResult, error) {
	f.lastTarget = container
	f.lastArgv = append([]string{}, argv...)
	return f.execRes, f.execErr
}

func setupSchedulesEnv(t *testing.T) (*schedules.Service, *http.ServeMux, *fakeRuntime, string, string) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "schedules.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if _, err := database.Exec(`INSERT INTO projects (id, name) VALUES ('proj-1', 'Demo')`); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO services (id, project_id, name, type) VALUES ('svc-1', 'proj-1', 'api', 'application')`); err != nil {
		t.Fatalf("seed service: %v", err)
	}

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	mw := auth.NewMiddleware(authSvc)
	mw.SetAccessChecker(auth.NewAccessChecker(database.DB))

	ctx := context.Background()
	admin, noExecTok, err := authSvc.SetupAdmin(ctx, "Admin", "admin@example.com", "supersecret123")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	execPerms := auth.AllPermissions()
	execPerms.CanExecContainers = true
	if _, err := database.Exec(`UPDATE users SET permissions_json = ? WHERE id = ?`, mustJSON(execPerms), admin.ID); err != nil {
		t.Fatalf("grant exec: %v", err)
	}
	admin.Permissions.CanExecContainers = true
	execTokResp, err := authSvc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{
		Name:        "exec-token",
		Preset:      "custom",
		Permissions: &execPerms,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create exec token: %v", err)
	}
	noExecPerms := auth.AllPermissions()
	noExecTokResp, err := authSvc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{
		Name:        "no-exec-token",
		Preset:      "custom",
		Permissions: &noExecPerms,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create no-exec token: %v", err)
	}
	_ = noExecTok

	rt := &fakeRuntime{
		containers: []podman.ContainerItem{
			{ID: "c1", Names: []string{"/svc-1-api"}, Labels: map[string]string{"gopod.service": "svc-1"}},
		},
		execRes: runtime.ExecResult{Stdout: strings.Repeat("a", 5000), ExitCode: 0, DurationMs: 12},
	}
	svc := schedules.NewService(schedules.NewStore(database.DB), rt, func(_ context.Context, id string) (string, error) {
		if id == "svc-1" {
			return "proj-1", nil
		}
		return "", schedules.ErrNotFound
	})
	if err := svc.Start(ctx); err != nil {
		t.Fatalf("start scheduler: %v", err)
	}
	t.Cleanup(svc.Stop)

	mux := http.NewServeMux()
	schedules.NewHandler(svc, mw).RegisterRoutes(mux)
	return svc, mux, rt, execTokResp.Token, noExecTokResp.Token
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestSchedulesCRUDValidationAndRBAC(t *testing.T) {
	svc, mux, rt, execTok, noExecTok := setupSchedulesEnv(t)
	ctx := context.Background()

	// Invalid cron and empty argv rejected
	if _, err := svc.Create(ctx, "svc-1", schedules.CreateRequest{Name: "bad", Cron: "nope", Argv: []string{"echo"}}, "a", ""); !errors.Is(err, schedules.ErrBadInput) {
		t.Fatalf("expected bad cron error, got %v", err)
	}
	if _, err := svc.Create(ctx, "svc-1", schedules.CreateRequest{Name: "bad", Cron: "0 * * * *", Argv: nil}, "a", ""); !errors.Is(err, schedules.ErrBadInput) {
		t.Fatalf("expected bad argv error, got %v", err)
	}

	// Token without canExecContainers must receive 403 on POST
	req := httptest.NewRequest(http.MethodPost, "/api/services/svc-1/schedules", bytes.NewReader([]byte(`{"name":"job","cron":"0 * * * *","argv":["echo","hi"]}`)))
	req.Header.Set("Authorization", "Bearer "+noExecTok)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without canExecContainers, got %d (%s)", rr.Code, rr.Body.String())
	}

	// Token with canExecContainers creates & runs schedule
	req = httptest.NewRequest(http.MethodPost, "/api/services/svc-1/schedules", bytes.NewReader([]byte(`{"name":"cleanup","cron":"0 3 * * *","argv":["echo","ok"]}`)))
	req.Header.Set("Authorization", "Bearer "+execTok)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", rr.Code, rr.Body.String())
	}
	var created schedules.Schedule
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}

	// Run now verifies output truncation to 4096 bytes
	req = httptest.NewRequest(http.MethodPost, "/api/services/svc-1/schedules/"+created.ID+"/run", nil)
	req.Header.Set("Authorization", "Bearer "+execTok)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on run, got %d (%s)", rr.Code, rr.Body.String())
	}
	var runRes schedules.RunResult
	_ = json.Unmarshal(rr.Body.Bytes(), &runRes)
	if runRes.Status != "succeeded" || len(runRes.Output) != schedules.MaxOutputBytes {
		t.Fatalf("unexpected run result: status=%s outLen=%d", runRes.Status, len(runRes.Output))
	}
	if rt.lastTarget != "svc-1-api" || len(rt.lastArgv) != 2 {
		t.Fatalf("unexpected exec target/argv: %q %v", rt.lastTarget, rt.lastArgv)
	}

	// Delete succeeds
	req = httptest.NewRequest(http.MethodDelete, "/api/services/svc-1/schedules/"+created.ID, nil)
	req.Header.Set("Authorization", "Bearer "+execTok)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d", rr.Code)
	}
}
