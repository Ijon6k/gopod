package ingress

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

func TestGenerateCaddyfilePanelDomainLock(t *testing.T) {
	r := NewReconciler("unix:///tmp/caddy-admin.sock", filepath.Join(t.TempDir(), "Caddyfile"))
	r.SetControlPort("8085")

	// Default: :80 catch-all returns 404 so unknown hosts never reach the dashboard
	def := r.GenerateCaddyfile(nil)
	if !strings.Contains(def, ":80 {") || !strings.Contains(def, `respond "Not Found" 404`) {
		t.Fatalf("expected default :80 404 responder in Caddyfile:\n%s", def)
	}
	if strings.Contains(def, "reverse_proxy") {
		t.Fatalf("expected default Caddyfile without panel domain to avoid reverse_proxy on :80:\n%s", def)
	}

	// Configured domain: panel domain served cleanly and :80 still returns 404
	r.SetPanelSettings(PanelSettings{
		Domain:       "panel.homelab.my.id",
		TLS:          true,
		LockCatchall: true,
	})
	locked := r.GenerateCaddyfile(nil)
	if !strings.Contains(locked, "panel.homelab.my.id {") || !strings.Contains(locked, "reverse_proxy") {
		t.Fatalf("expected panel domain site block in Caddyfile:\n%s", locked)
	}
	if !strings.Contains(locked, `respond "Not Found" 404`) {
		t.Fatalf("expected :80 404 responder in Caddyfile:\n%s", locked)
	}
}

func TestPanelSettingsValidationAndPersistence(t *testing.T) {
	// Locking without a domain must be rejected
	bad := PanelSettings{Domain: "", LockCatchall: true}
	if err := ValidatePanelSettings(&bad); err == nil {
		t.Fatal("expected error when locking catchall without domain")
	}

	// Wildcards and caddy metacharacters must be rejected
	inj := PanelSettings{Domain: "panel.example.com {\n respond \"pwned\"\n}", TLS: true}
	if err := ValidatePanelSettings(&inj); err == nil {
		t.Fatal("expected injection hostname to fail validation")
	}

	database, err := db.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	rec := NewReconciler("", filepath.Join(t.TempDir(), "Caddyfile"))
	svc := NewService(NewSQLiteRepository(database.DB), rec)
	svc.SetSettingsDB(database.DB)

	ctx := context.Background()
	saved, err := svc.SavePanelSettings(ctx, PanelSettings{
		Domain:       "https://Panel.Home.Local/",
		TLS:          true,
		LockCatchall: true,
	})
	if err != nil {
		t.Fatalf("SavePanelSettings failed: %v", err)
	}
	if saved.Domain != "panel.home.local" {
		t.Fatalf("expected normalized domain 'panel.home.local', got %q", saved.Domain)
	}

	loaded, err := svc.LoadPanelSettings(ctx)
	if err != nil {
		t.Fatalf("LoadPanelSettings failed: %v", err)
	}
	if loaded != saved {
		t.Fatalf("loaded = %+v, want %+v", loaded, saved)
	}
}
