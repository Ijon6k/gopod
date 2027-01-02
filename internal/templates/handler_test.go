package templates_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/templates"
)

func setupTemplateHandlerEnv(t *testing.T) (*http.ServeMux, *templates.Store, string, string, string, string) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "templates-handler.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	mw := auth.NewMiddleware(authSvc)
	mw.SetAccessChecker(auth.NewAccessChecker(database.DB))

	ctx := context.Background()
	admin, adminSessTok, err := authSvc.SetupAdmin(ctx, "Admin", "admin@example.com", "supersecret123")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	operatorResp, err := authSvc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{
		Name:   "Admin Operator Token",
		Preset: auth.TokenPresetOperator,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create operator token: %v", err)
	}
	sysadminResp, err := authSvc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{
		Name:   "Admin Sysadmin Token",
		Preset: auth.TokenPresetSysadmin,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create sysadmin token: %v", err)
	}

	store := templates.NewStore(database.DB)
	if err := store.SeedBuiltins(ctx); err != nil {
		t.Fatalf("seed builtins: %v", err)
	}
	builtins, err := store.List(ctx, "", "builtin", "")
	if err != nil || len(builtins) == 0 {
		t.Fatalf("list builtins: err=%v len=%d", err, len(builtins))
	}

	mux := http.NewServeMux()
	templates.NewHandler(store, mw, nil).RegisterRoutes(mux)

	return mux, store, adminSessTok, operatorResp.Token, sysadminResp.Token, builtins[0].ID
}

func doTemplateReq(mux *http.ServeMux, method, target, bearer string, body any) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Authorization", "Bearer "+bearer)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	return rr
}

func TestTemplateAdminGuardsAndDeletePermissions(t *testing.T) {
	mux, store, adminSessTok, operatorTok, sysadminTok, builtinID := setupTemplateHandlerEnv(t)
	ctx := context.Background()

	custom, err := store.Save(ctx, templates.Template{
		Name:    "Custom Echo",
		Origin:  "custom-feed",
		Source:  "custom",
		Compose: "services:\n  app:\n    image: nginx:alpine\n",
	})
	if err != nil {
		t.Fatalf("save custom template: %v", err)
	}

	updateBody := map[string]any{
		"name":    "Tampered",
		"compose": "services:\n  app:\n    image: busybox\n",
	}

	// Admin-owned Operator token (canCreate=true, canDelete=false) must be denied
	// on all built-in mutations and all DELETE endpoints.
	for _, tc := range []struct {
		name   string
		method string
		target string
		body   any
	}{
		{"operator put builtin", http.MethodPut, "/api/templates/" + builtinID, updateBody},
		{"operator delete builtin", http.MethodDelete, "/api/templates/" + builtinID, nil},
		{"operator clear builtins", http.MethodDelete, "/api/templates?source=builtin", nil},
		{"operator restore builtins", http.MethodPost, "/api/templates/restore-builtins", nil},
		{"operator delete custom", http.MethodDelete, "/api/templates/" + custom.ID, nil},
		{"operator delete origin", http.MethodDelete, "/api/templates?origin=custom-feed", nil},
	} {
		rr := doTemplateReq(mux, tc.method, tc.target, operatorTok, tc.body)
		if rr.Code != http.StatusForbidden {
			t.Errorf("%s: expected 403, got %d (%s)", tc.name, rr.Code, rr.Body.String())
		}
	}

	// Admin-owned Sysadmin API token (canDelete=true, still not session admin) must be
	// denied on built-in mutations, but allowed to delete custom templates.
	for _, tc := range []struct {
		name   string
		method string
		target string
		body   any
	}{
		{"sysadmin token put builtin", http.MethodPut, "/api/templates/" + builtinID, updateBody},
		{"sysadmin token delete builtin", http.MethodDelete, "/api/templates/" + builtinID, nil},
		{"sysadmin token clear builtins", http.MethodDelete, "/api/templates?source=builtin", nil},
		{"sysadmin token restore builtins", http.MethodPost, "/api/templates/restore-builtins", nil},
	} {
		rr := doTemplateReq(mux, tc.method, tc.target, sysadminTok, tc.body)
		if rr.Code != http.StatusForbidden {
			t.Errorf("%s: expected 403, got %d (%s)", tc.name, rr.Code, rr.Body.String())
		}
	}

	rrCustomDel := doTemplateReq(mux, http.MethodDelete, "/api/templates/"+custom.ID, sysadminTok, nil)
	if rrCustomDel.Code != http.StatusOK {
		t.Fatalf("sysadmin token delete custom: expected 200, got %d (%s)", rrCustomDel.Code, rrCustomDel.Body.String())
	}

	// Admin session retains full built-in management rights.
	rrClear := doTemplateReq(mux, http.MethodDelete, "/api/templates?source=builtin", adminSessTok, nil)
	if rrClear.Code != http.StatusOK {
		t.Fatalf("admin session clear builtins: expected 200, got %d (%s)", rrClear.Code, rrClear.Body.String())
	}
	rrRestore := doTemplateReq(mux, http.MethodPost, "/api/templates/restore-builtins", adminSessTok, nil)
	if rrRestore.Code != http.StatusOK {
		t.Fatalf("admin session restore builtins: expected 200, got %d (%s)", rrRestore.Code, rrRestore.Body.String())
	}
}
