package projects

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func newProjectEnvFixture(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	tmpDir := t.TempDir()
	t.Setenv("GOPOD_ENCRYPTION_KEY", "unit-test-project-env-key")
	if err := crypto.InitMasterKey(tmpDir); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
		CREATE TABLE projects (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			env_vars_encrypted TEXT DEFAULT '',
			env_raw_encrypted TEXT DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO projects (id, name, description) VALUES ('shop', 'Web Shop', 'Storefront');
	`)
	if err != nil {
		t.Fatalf("seed schema: %v", err)
	}
	return NewService(NewSQLiteRepository(db)), db
}

func TestProjectSharedEnvEncryptionAndSecretPreservation(t *testing.T) {
	svc, db := newProjectEnvFixture(t)
	ctx := context.Background()

	saved, raw, err := svc.UpdateProjectEnv(ctx, "shop", []services.EnvVar{
		{Key: "APP_ENV", Value: "production", Secret: false},
		{Key: "DB_PASS", Value: "super-secret-value", Secret: true},
	}, "APP_ENV=production\nDB_PASS=super-secret-value")
	if err != nil {
		t.Fatalf("UpdateProjectEnv: %v", err)
	}
	if len(saved) != 2 || raw == "" {
		t.Fatalf("unexpected saved result: %+v raw=%q", saved, raw)
	}

	// Ensure stored database values are encrypted (not plaintext)
	var encVars, encRaw string
	if err := db.QueryRow("SELECT env_vars_encrypted, env_raw_encrypted FROM projects WHERE id = 'shop'").Scan(&encVars, &encRaw); err != nil {
		t.Fatalf("query raw columns: %v", err)
	}
	if bytes.Contains([]byte(encVars), []byte("super-secret-value")) || bytes.Contains([]byte(encRaw), []byte("super-secret-value")) {
		t.Fatal("secret value must not be stored in plaintext")
	}

	// Update with masked secret -> existing secret value must be preserved
	updated, _, err := svc.UpdateProjectEnv(ctx, "shop", []services.EnvVar{
		{Key: "APP_ENV", Value: "staging", Secret: false},
		{Key: "DB_PASS", Value: services.EnvSecretMask, Secret: true},
	}, "APP_ENV=staging\nDB_PASS="+services.EnvSecretMask)
	if err != nil {
		t.Fatalf("UpdateProjectEnv (preserve secret): %v", err)
	}
	if updated[0].Value != "staging" || updated[1].Value != "super-secret-value" || !updated[1].Secret {
		t.Fatalf("expected preserved secret, got %+v", updated)
	}

	// Redaction hides secret in both structured and raw outputs
	redacted := RedactProjectEnvMasks(updated, "APP_ENV=staging\nDB_PASS=super-secret-value")
	if redacted.EnvVars[1].Value != services.EnvSecretMask {
		t.Fatalf("expected masked secret in redacted vars, got %+v", redacted.EnvVars[1])
	}
	if bytes.Contains([]byte(redacted.EnvRaw), []byte("super-secret-value")) {
		t.Fatalf("expected masked secret in raw env, got %q", redacted.EnvRaw)
	}
}

func TestProjectEnvHandlerRBAC(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("GOPOD_ENCRYPTION_KEY", "unit-test-project-env-rbac-key")
	if err := crypto.InitMasterKey(tmpDir); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(tmpDir, "rbac.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	authSvc := auth.NewService(auth.NewSQLiteRepository(database.DB))
	_, _, _ = authSvc.SetupAdminWithMeta(context.Background(), "Admin", "admin@local.dev", "adminpass123", "127.0.0.1", "test")
	svc := NewService(NewSQLiteRepository(database.DB))
	mw := auth.NewMiddleware(authSvc)
	h := NewHandler(svc, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	// Unauthenticated request -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/projects/shop/env", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated GET, got %d", w.Code)
	}

	body, _ := json.Marshal(ProjectEnv{EnvVars: []services.EnvVar{{Key: "K", Value: "V"}}})
	req = httptest.NewRequest(http.MethodPut, "/api/projects/shop/env", bytes.NewReader(body))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated PUT, got %d", w.Code)
	}
}
