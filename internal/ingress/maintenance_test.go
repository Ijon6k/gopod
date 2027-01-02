package ingress

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
)

func TestGenerateCaddyfile_MaintenanceModeAndDelimiterSafety(t *testing.T) {
	r := NewReconciler("http://127.0.0.1:2019", "")

	// Default maintenance page
	cf := r.GenerateCaddyfile([]Domain{{
		ID:                 "d1",
		Hostname:           "maint.example.com",
		ServiceID:          "svc-1",
		ContainerPort:      8080,
		MaintenanceEnabled: true,
	}})
	if !strings.Contains(cf, "respond <<GOPOD_MAINT_EOF 503") || !strings.Contains(cf, "Service under maintenance") {
		t.Fatalf("expected 503 default maintenance block, got:\n%s", cf)
	}
	if strings.Contains(cf, "reverse_proxy svc-1:8080") {
		t.Fatalf("maintenance domain must not reverse_proxy upstream:\n%s", cf)
	}

	// Custom HTML containing default delimiter must auto-bump delimiter to stay safe
	evilHTML := "<h1>Down</h1>GOPOD_MAINT_EOF<p>Still maintenance</p>"
	cfEvil := r.GenerateCaddyfile([]Domain{{
		ID:                 "d2",
		Hostname:           "custom.example.com",
		ServiceID:          "svc-2",
		ContainerPort:      3000,
		MaintenanceEnabled: true,
		MaintenanceHTML:    evilHTML,
	}})
	if !strings.Contains(cfEvil, "respond <<GOPOD_MAINT_EOF_1 503") {
		t.Fatalf("expected bumped heredoc delimiter to prevent breakout, got:\n%s", cfEvil)
	}
}

func TestSetDomainMaintenanceAndRBAC(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "maint.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	_, err = database.DB.Exec(`
		INSERT INTO projects (id, name) VALUES ('proj-1', 'Alpha');
		INSERT INTO services (id, project_id, name, type) VALUES ('svc-1', 'proj-1', 'web', 'application');
	`)
	if err != nil {
		t.Fatalf("seed db: %v", err)
	}

	svc := NewService(NewSQLiteRepository(database.DB), NewReconciler("http://127.0.0.1:2019", ""))
	d, err := svc.CreateDomain(ctx, Domain{
		ProjectID:     "proj-1",
		ServiceID:     "svc-1",
		Hostname:      "app.example.com",
		ContainerPort: 80,
	})
	if err != nil {
		t.Fatalf("CreateDomain: %v", err)
	}

	custom := "<h1>Back at 14:00 UTC</h1>"
	updated, err := svc.SetDomainMaintenance(ctx, d.ID, true, &custom)
	if err != nil {
		t.Fatalf("SetDomainMaintenance: %v", err)
	}
	if !updated.MaintenanceEnabled || updated.MaintenanceHTML != custom {
		t.Fatalf("unexpected updated domain: %+v", updated)
	}

	// Reject oversized HTML
	huge := strings.Repeat("a", 65*1024)
	if _, err := svc.SetDomainMaintenance(ctx, d.ID, true, &huge); err == nil {
		t.Fatal("expected error for maintenance HTML exceeding 64 KiB")
	}

	// RBAC: unauthenticated -> 401
	authSvc := auth.NewService(auth.NewSQLiteRepository(database.DB))
	_, _, _ = authSvc.SetupAdminWithMeta(ctx, "Admin", "admin@local.dev", "adminpass123", "127.0.0.1", "test")
	mw := auth.NewMiddleware(authSvc)
	h := NewHandler(svc, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodPost, "/api/domains/"+d.ID+"/maintenance", bytes.NewBufferString(`{"enabled":false}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", w.Code)
	}
}
