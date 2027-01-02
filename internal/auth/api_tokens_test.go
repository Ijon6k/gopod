package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
)

func setupTokenTestEnv(t *testing.T) (*auth.Service, *auth.Middleware, *auth.Handler, *audit.Service, *auth.User, string, *db.DB) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "tokens.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	repo := auth.NewSQLiteRepository(database.DB)
	svc := auth.NewService(repo)
	auditSvc := audit.NewService(audit.NewSQLiteRepository(database.DB))
	svc.SetAuditRecorder(auditSvc)
	mw := auth.NewMiddleware(svc)
	mw.SetAccessChecker(auth.NewAccessChecker(database.DB))
	handler := auth.NewHandler(svc)

	user, sessTok, err := svc.SetupAdmin(context.Background(), "Admin", "admin@example.com", "supersecret123")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	return svc, mw, handler, auditSvc, user, sessTok, database
}

func TestAPITokenHashNoPlaintextAndSysadminDefaultRevealOff(t *testing.T) {
	svc, _, _, auditSvc, admin, _, database := setupTokenTestEnv(t)
	ctx := context.Background()

	resp, err := svc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{
		Name:   "CI Sysadmin",
		Preset: auth.TokenPresetSysadmin,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	if !strings.HasPrefix(resp.Token, auth.APITokenPrefix) {
		t.Fatalf("expected gp_ prefix, got %q", resp.Token)
	}
	if resp.APIToken.Permissions.CanRevealSecrets {
		t.Fatal("sysadmin preset must keep canRevealSecrets OFF by default")
	}
	if !resp.APIToken.Permissions.CanDeleteServices || !resp.APIToken.Permissions.CanDeployServices {
		t.Fatal("sysadmin preset should grant deploy & delete permissions")
	}

	// Verify DB stores SHA-256 hex hash and never plaintext.
	var storedHash string
	if err := database.QueryRow(`SELECT token_hash FROM api_tokens WHERE id = ?`, resp.APIToken.ID).Scan(&storedHash); err != nil {
		t.Fatalf("query token_hash: %v", err)
	}
	if storedHash == resp.Token || strings.Contains(storedHash, "gp_") {
		t.Fatal("plaintext token must never be stored in SQLite")
	}
	if storedHash != auth.HashAPIToken(resp.Token) || len(storedHash) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex hash, got %q", storedHash)
	}

	// Verify audit log recorded creation.
	logs, err := auditSvc.List(ctx, "security", 10)
	if err != nil || len(logs) == 0 || logs[0].Action != "api_token.create" {
		t.Fatalf("expected api_token.create audit log, got %+v (err=%v)", logs, err)
	}
}

func TestAPITokenMiddlewareLiveSwitchExpiryRevokeAndScope(t *testing.T) {
	svc, mw, handler, _, admin, sessTok, database := setupTokenTestEnv(t)
	ctx := context.Background()

	// Create Observer token scoped to project "proj-a".
	created, err := svc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{
		Name:         "Scoped Observer",
		Preset:       auth.TokenPresetObserver,
		ProjectScope: "proj-a",
	}, "10.0.0.2")
	if err != nil {
		t.Fatalf("create token: %v", err)
	}

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	mux.HandleFunc("GET /api/test/deploy", mw.RequirePermission(auth.PermissionDeployServices, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	mux.HandleFunc("GET /api/test/admin", mw.RequireAdmin(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	mux.HandleFunc("GET /api/test/project/{id}", mw.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		if !mw.CanAccessProject(r, r.PathValue("id")) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	doReq := func(method, path, bearer string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}

	// 1. Observer cannot deploy (no admin bypass even though owner is admin).
	if rr := doReq("GET", "/api/test/deploy", created.Token, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("observer deploy got %d, want 403", rr.Code)
	}
	// 2. API token never passes RequireAdmin and cannot manage tokens.
	if rr := doReq("GET", "/api/test/admin", created.Token, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("token RequireAdmin got %d, want 403", rr.Code)
	}
	if rr := doReq("GET", "/api/auth/tokens", created.Token, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("token listing /api/auth/tokens got %d, want 403", rr.Code)
	}
	// 3. Project scope enforced: proj-a allowed, proj-b denied.
	if rr := doReq("GET", "/api/test/project/proj-a", created.Token, nil); rr.Code != http.StatusOK {
		t.Fatalf("proj-a got %d, want 200", rr.Code)
	}
	if rr := doReq("GET", "/api/test/project/proj-b", created.Token, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("proj-b got %d, want 403", rr.Code)
	}

	// 4. Live mode switch to Operator via session PATCH -> next request immediately allowed!
	if rr := doReq("PATCH", "/api/auth/tokens/"+created.APIToken.ID, sessTok, map[string]any{"preset": "operator"}); rr.Code != http.StatusOK {
		t.Fatalf("live mode switch PATCH got %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doReq("GET", "/api/test/deploy", created.Token, nil); rr.Code != http.StatusOK {
		t.Fatalf("operator deploy after live switch got %d, want 200", rr.Code)
	}

	// 5. Revoke token -> immediate 401.
	if rr := doReq("DELETE", "/api/auth/tokens/"+created.APIToken.ID, sessTok, nil); rr.Code != http.StatusOK {
		t.Fatalf("revoke got %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doReq("GET", "/api/test/deploy", created.Token, nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token got %d, want 401", rr.Code)
	}

	// 6. Expired token -> 401.
	expTok, err := svc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{
		Name:   "Soon Expired",
		Preset: auth.TokenPresetObserver,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create expTok: %v", err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	if _, err := database.Exec(`UPDATE api_tokens SET expires_at = ? WHERE id = ?`, past, expTok.APIToken.ID); err != nil {
		t.Fatalf("backdate expires_at: %v", err)
	}
	if rr := doReq("GET", "/api/auth/whoami", expTok.Token, nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expired token whoami got %d, want 401", rr.Code)
	}
}

func TestAPITokenRejectsPermissionEscalationAndPersistsAdminExecOptIn(t *testing.T) {
	svc, _, handler, _, admin, _, database := setupTokenTestEnv(t)
	ctx := context.Background()
	access := auth.NewAccessChecker(database.DB)
	svc.SetAccessChecker(access)

	// Create a project so the member can be scoped to it.
	if _, err := database.Exec(`INSERT INTO projects (id, name, created_at) VALUES ('proj-a', 'Project A', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	obsPerms, _ := auth.PresetPermissions(auth.TokenPresetObserver)
	memberSummary, err := access.CreateManagedUser(ctx, auth.CreateUserRequest{
		Name:        "Observer Member",
		Email:       "observer@example.com",
		Password:    "password123",
		Role:        "member",
		Permissions: &obsPerms,
		ProjectIDs:  []string{"proj-a"},
	})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	member, memberSess, err := svc.Login(ctx, "observer@example.com", "password123")
	if err != nil {
		t.Fatalf("login member: %v", err)
	}

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	// 1. Observer member trying to create a sysadmin token gets 403.
	body, _ := json.Marshal(map[string]any{"name": "Escalated", "preset": "sysadmin", "projectScope": "proj-a"})
	req := httptest.NewRequest("POST", "/api/auth/tokens", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+memberSess)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("observer creating sysadmin token got %d (%s), want 403", rr.Code, rr.Body.String())
	}

	// 2. Observer member creating an unscoped or out-of-scope observer token gets 403.
	if _, err := svc.CreateAPIToken(ctx, member, auth.CreateAPITokenRequest{Name: "Unscoped", Preset: auth.TokenPresetObserver}, "127.0.0.1"); err == nil {
		t.Fatal("expected non-admin unscoped token to be rejected")
	}
	if _, err := svc.CreateAPIToken(ctx, member, auth.CreateAPITokenRequest{Name: "WrongProj", Preset: auth.TokenPresetObserver, ProjectScope: "proj-b"}, "127.0.0.1"); err == nil {
		t.Fatal("expected out-of-scope project token to be rejected")
	}
	// In-scope observer token succeeds.
	if _, err := svc.CreateAPIToken(ctx, member, auth.CreateAPITokenRequest{Name: "Valid Obs", Preset: auth.TokenPresetObserver, ProjectScope: "proj-a"}, "127.0.0.1"); err != nil {
		t.Fatalf("expected valid observer token, got %v", err)
	}

	// 3. Admin without canExecContainers cannot mint token with canExecContainers=true.
	execPerms, _ := auth.PresetPermissions(auth.TokenPresetObserver)
	execPerms.CanExecContainers = true
	if _, err := svc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{Name: "Exec Probe", Permissions: &execPerms}, "127.0.0.1"); err == nil {
		t.Fatal("expected admin without canExecContainers opt-in to be rejected")
	}

	// 4. Updating admin with canExecContainers=true persists it and allows minting exec token.
	adminExec := auth.UserPermissions{CanExecContainers: true}
	if _, err := access.UpdateManagedUser(ctx, admin.ID, admin.ID, auth.UpdateUserRequest{Permissions: &adminExec}); err != nil {
		t.Fatalf("UpdateManagedUser admin exec: %v", err)
	}
	repo := auth.NewSQLiteRepository(database.DB)
	reloaded, err := repo.GetUserByID(ctx, admin.ID)
	if err != nil || reloaded == nil || !reloaded.Permissions.CanExecContainers {
		t.Fatalf("admin canExecContainers was not persisted: %+v err=%v", reloaded, err)
	}
	if _, err := svc.CreateAPIToken(ctx, reloaded, auth.CreateAPITokenRequest{Name: "Exec Probe", Permissions: &execPerms}, "127.0.0.1"); err != nil {
		t.Fatalf("expected admin with canExecContainers opt-in to mint exec token, got %v", err)
	}
	_ = memberSummary
}
