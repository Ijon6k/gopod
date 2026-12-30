package githubapp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func generateTestRSAKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	der := x509.MarshalPKCS1PrivateKey(key)
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der}))
}

func setupTestGitHubAppEnv(t *testing.T) (*Service, *SQLiteRepository, string) {
	t.Helper()
	tmp := t.TempDir()
	if err := crypto.InitMasterKey(tmp); err != nil {
		t.Fatalf("init master key: %v", err)
	}
	database, err := db.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	repo := NewSQLiteRepository(database.DB)
	return NewService(repo, nil), repo, generateTestRSAKeyPEM(t)
}

type mockDispatcher struct {
	targets   []PushTarget
	triggered []string
}

func (m *mockDispatcher) ListGitHubAppTargets(ctx context.Context, appID string) ([]PushTarget, error) {
	return m.targets, nil
}

func (m *mockDispatcher) TriggerGitHubAppDeploy(ctx context.Context, serviceID, branch, commit string) error {
	m.triggered = append(m.triggered, serviceID+":"+branch+":"+commit)
	return nil
}

func TestSignAppJWTAndManifestConversion(t *testing.T) {
	_, repo, pemKey := setupTestGitHubAppEnv(t)
	_ = repo

	jwtStr, err := SignAppJWT(4242, "Iv1.test", pemKey)
	if err != nil {
		t.Fatalf("SignAppJWT failed: %v", err)
	}
	if len(strings.Split(jwtStr, ".")) != 3 {
		t.Fatalf("expected 3 JWT segments, got %q", jwtStr)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app-manifests/temp-code-123/conversions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             9988,
				"slug":           "gopod-test",
				"name":           "GoPod Test",
				"client_id":      "Iv1.abc",
				"client_secret":  "sec123",
				"webhook_secret": "whsec123",
				"pem":            pemKey,
				"html_url":       "https://github.com/apps/gopod-test",
				"owner":          map[string]string{"login": "pixy", "type": "User"},
			})
		case "/app/installations":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 777111, "account": map[string]string{"login": "pixy", "type": "User"}},
			})
		case "/app/installations/777111/access_tokens":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "ghs_test_install_token",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient()
	client.apiBase = srv.URL
	svc := NewService(repo, client)

	setup, err := svc.CreateManifest("https://panel.example.com", "My GoPod", "")
	if err != nil {
		t.Fatalf("CreateManifest failed: %v", err)
	}
	if !strings.Contains(setup.Manifest, "panel.example.com/api/webhooks/github-app") {
		t.Fatalf("expected webhook URL in manifest, got %s", setup.Manifest)
	}

	created, err := svc.CompleteManifestCallback(context.Background(), "temp-code-123", setup.State)
	if err != nil {
		t.Fatalf("CompleteManifestCallback failed: %v", err)
	}
	if created.AppID != 9988 || !created.HasPrivateKey || !created.HasWebhookSecret {
		t.Fatalf("unexpected created app: %+v", created)
	}
	// Replay of same state must be rejected.
	if _, err := svc.CompleteManifestCallback(context.Background(), "temp-code-123", setup.State); err == nil {
		t.Fatalf("expected replayed manifest state to fail")
	}

	synced, err := svc.SyncInstallations(context.Background(), created.ID, 0)
	if err != nil {
		t.Fatalf("SyncInstallations failed: %v", err)
	}
	if !synced.Connected || synced.InstallationID != 777111 {
		t.Fatalf("expected connected installation 777111, got %+v", synced)
	}

	tok, err := svc.GetCloneToken(context.Background(), created.ID)
	if err != nil || tok != "ghs_test_install_token" {
		t.Fatalf("expected clone token, got %q err=%v", tok, err)
	}
}

func TestCreateManifestStateOrgAndPrivateIPValidation(t *testing.T) {
	svc, _, _ := setupTestGitHubAppEnv(t)

	// Private LAN IPs are allowed for manifest registration (browser redirect works),
	// with webhooks omitted because GitHub servers cannot reach private LAN addresses.
	for _, lanOrigin := range []string{
		"http://192.168.1.10",
		"http://10.0.0.5:8085",
		"http://172.16.0.10:8085",
		"http://169.254.1.2",
	} {
		lanSetup, err := svc.CreateManifest(lanOrigin, "test-app", "")
		if err != nil {
			t.Fatalf("expected private LAN origin %q to be allowed, got: %v", lanOrigin, err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(lanSetup.Manifest), &m); err != nil {
			t.Fatalf("unmarshal LAN manifest: %v", err)
		}
		if _, hasHook := m["hook_attributes"]; hasHook {
			t.Errorf("expected hook_attributes omitted for private LAN origin %q", lanOrigin)
		}
		if _, hasEvents := m["default_events"]; hasEvents {
			t.Errorf("expected default_events omitted for private LAN origin %q", lanOrigin)
		}
	}

	// Localhost stays allowed for local development flows (with webhooks omitted).
	localSetup, err := svc.CreateManifest("http://localhost:8085", "local-app", "")
	if err != nil {
		t.Fatalf("expected localhost origin to be allowed, got: %v", err)
	}
	var localManifest map[string]any
	if err := json.Unmarshal([]byte(localSetup.Manifest), &localManifest); err != nil {
		t.Fatalf("unmarshal local manifest: %v", err)
	}
	if _, hasHook := localManifest["hook_attributes"]; hasHook {
		t.Fatalf("expected hook_attributes omitted for localhost origin")
	}
	if !strings.Contains(localSetup.ActionURL, "/settings/apps/new?state="+localSetup.State) {
		t.Fatalf("expected state in action URL, got %q", localSetup.ActionURL)
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(localSetup.Manifest), &parsed); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	redir, _ := parsed["redirect_url"].(string)
	if strings.Contains(redir, "state=") {
		t.Fatalf("redirect_url must not contain state query param, got %q", redir)
	}
	cbs, ok := parsed["callback_urls"].([]any)
	if !ok || len(cbs) != 1 || cbs[0] != "http://localhost:8085/api/github-app/callback" {
		t.Fatalf("expected callback_urls in manifest, got %#v", parsed["callback_urls"])
	}

	// Organization URL must use /organizations/{org}/settings/apps/new?state=...
	orgSetup, err := svc.CreateManifest("https://panel.example.com", "org-app", "acme-org")
	if err != nil {
		t.Fatalf("CreateManifest org failed: %v", err)
	}
	wantOrgPrefix := "/organizations/acme-org/settings/apps/new?state=" + orgSetup.State
	if !strings.Contains(orgSetup.ActionURL, wantOrgPrefix) {
		t.Fatalf("expected org action URL containing %q, got %q", wantOrgPrefix, orgSetup.ActionURL)
	}
}

func TestManifestStateSurvivesRestartAndRejectsReplay(t *testing.T) {
	svcA, repo, pemKey := setupTestGitHubAppEnv(t)

	setup, err := svcA.CreateManifest("https://panel.example.com", "restart-app", "")
	if err != nil {
		t.Fatalf("CreateManifest failed: %v", err)
	}

	// Simulate a process restart by constructing a brand-new Service sharing the same SQLite repo.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app-manifests/code-after-restart/conversions" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             4242,
				"slug":           "restart-app",
				"name":           "Restart App",
				"client_id":      "Iv1.restart",
				"client_secret":  "sec",
				"webhook_secret": "whsec",
				"pem":            pemKey,
				"html_url":       "https://github.com/apps/restart-app",
				"owner":          map[string]string{"login": "pixy", "type": "User"},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	client := NewClient()
	client.apiBase = srv.URL
	svcB := NewService(repo, client)

	created, err := svcB.CompleteManifestCallback(context.Background(), "code-after-restart", setup.State)
	if err != nil {
		t.Fatalf("expected persisted state to succeed after restart, got: %v", err)
	}
	if created == nil || created.AppID != 4242 {
		t.Fatalf("unexpected created app: %+v", created)
	}
	if _, err := svcB.CompleteManifestCallback(context.Background(), "code-after-restart", setup.State); err == nil {
		t.Fatalf("expected replayed state after restart to be rejected")
	}
}

func TestWebhookSignatureAndDispatch(t *testing.T) {
	svc, repo, pemKey := setupTestGitHubAppEnv(t)
	app := GitHubApp{
		ID:             "ghapp-1",
		Name:           "GoPod",
		Slug:           "gopod",
		AppID:          101,
		ClientID:       "Iv1.101",
		WebhookSecret:  "super-webhook-secret",
		PrivateKey:     pemKey,
		InstallationID: 555,
	}
	if err := repo.Create(context.Background(), app); err != nil {
		t.Fatalf("create app: %v", err)
	}

	disp := &mockDispatcher{
		targets: []PushTarget{
			{
				ServiceID:   "svc-api",
				ServiceName: "api",
				GithubAppID: "ghapp-1",
				GithubOwner: "acme",
				GithubRepo:  "webapp",
				Branch:      "main",
				AutoDeploy:  true,
			},
			{
				ServiceID:   "svc-staging",
				ServiceName: "staging",
				GithubAppID: "ghapp-1",
				GithubOwner: "acme",
				GithubRepo:  "webapp",
				Branch:      "staging",
				AutoDeploy:  true,
			},
		},
	}
	svc.SetDispatcher(disp)

	payload := []byte(`{"ref":"refs/heads/main","after":"abc123","installation":{"id":555},"repository":{"full_name":"acme/webapp"}}`)
	mac := hmac.New(sha256.New, []byte("super-webhook-secret"))
	mac.Write(payload)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	// Invalid signature fails closed
	if _, code, err := svc.HandleWebhook(context.Background(), "push", "deliv-bad", "sha256=deadbeef", 101, payload); err == nil || code != 401 {
		t.Fatalf("expected 401 on invalid signature, got code=%d err=%v", code, err)
	}

	// Valid signature dispatches matching branch only
	res, code, err := svc.HandleWebhook(context.Background(), "push", "deliv-1", sig, 101, payload)
	if err != nil || code != 202 {
		t.Fatalf("expected 202 accepted, got code=%d err=%v", code, err)
	}
	if len(res.Triggered) != 1 || res.Triggered[0] != "api" || len(disp.triggered) != 1 {
		t.Fatalf("unexpected triggered services: res=%+v disp=%+v", res, disp.triggered)
	}

	// Duplicate delivery ID ignored
	dupRes, dupCode, dupErr := svc.HandleWebhook(context.Background(), "push", "deliv-1", sig, 101, payload)
	if dupErr != nil || dupCode != 200 || dupRes.Status != "ignored" {
		t.Fatalf("expected duplicate delivery ignored, got code=%d res=%+v err=%v", dupCode, dupRes, dupErr)
	}
}

func TestHandlerRBACAndInstallCallback(t *testing.T) {
	tmp := t.TempDir()
	_ = crypto.InitMasterKey(tmp)
	database, err := db.Open(filepath.Join(tmp, "gh_handler.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	mw := auth.NewMiddleware(authSvc)
	ac := auth.NewAccessChecker(database.DB)
	mw.SetAccessChecker(ac)

	ctx := context.Background()
	_, _, _ = authSvc.SetupAdminWithMeta(ctx, "Admin", "admin@local.dev", "adminpass123", "127.0.0.1", "test")
	_, adminTok, _ := authSvc.LoginWithMeta(ctx, "admin@local.dev", "adminpass123", "127.0.0.1", "test")
	_, _ = ac.CreateManagedUser(ctx, auth.CreateUserRequest{
		Email:       "viewer@local.dev",
		Name:        "Viewer",
		Password:    "viewerpass123",
		Role:        "member",
		Permissions: &auth.UserPermissions{CanCreateServices: false},
	})
	_, viewerTok, _ := authSvc.LoginWithMeta(ctx, "viewer@local.dev", "viewerpass123", "127.0.0.1", "test")

	svc := NewService(NewSQLiteRepository(database.DB), nil)
	h := NewHandler(svc, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	for _, path := range []string{
		"/api/github-apps",
		"/api/github-apps/gh-1/repositories",
		"/api/github-apps/gh-1/branches?repo=a/b",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+viewerTok)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("GET %s by unprivileged member got %d, want 403", path, rr.Code)
		}
	}

	reqMissing := httptest.NewRequest(http.MethodGet, "/api/github-app/install-callback", nil)
	reqMissing.Header.Set("Authorization", "Bearer "+adminTok)
	rrMissing := httptest.NewRecorder()
	mux.ServeHTTP(rrMissing, reqMissing)
	if loc := rrMissing.Header().Get("Location"); !strings.Contains(loc, "error=missing_installation_id") {
		t.Fatalf("expected missing_installation_id redirect, got %q", loc)
	}

	reqPending := httptest.NewRequest(http.MethodGet, "/api/github-app/install-callback?setup_action=request", nil)
	reqPending.Header.Set("Authorization", "Bearer "+adminTok)
	rrPending := httptest.NewRecorder()
	mux.ServeHTTP(rrPending, reqPending)
	if loc := rrPending.Header().Get("Location"); !strings.Contains(loc, "pending=1") {
		t.Fatalf("expected pending=1 redirect, got %q", loc)
	}
}
