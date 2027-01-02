package dns

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func TestDNSProviderSQLiteAndRBAC(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("GOPOD_ENCRYPTION_KEY", "unit-test-dns-key")
	if err := crypto.InitMasterKey(tmpDir); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(tmpDir, "dns.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	svc := NewService(NewSQLiteRepository(database.DB))

	created, err := svc.Create(ctx, ProviderInput{
		Name:         "Primary CF",
		ProviderType: "cloudflare",
		Credentials:  map[string]string{"apiToken": "cf-secret-token-123"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !created.HasCredentials || created.ProviderType != "cloudflare" {
		t.Fatalf("unexpected created provider: %+v", created)
	}

	// Ensure credentials are encrypted at rest and never serialized in JSON
	var rawEnc string
	if err := database.DB.QueryRow("SELECT credentials_encrypted FROM dns_providers WHERE id = ?", created.ID).Scan(&rawEnc); err != nil {
		t.Fatalf("scan creds: %v", err)
	}
	if strings.Contains(rawEnc, "cf-secret-token-123") {
		t.Fatal("DNS credentials must be encrypted in SQLite")
	}
	jb, _ := json.Marshal(created)
	if strings.Contains(string(jb), "cf-secret-token-123") {
		t.Fatal("DNS credentials must never serialize in JSON")
	}

	// Update name without credentials preserves stored credentials
	updated, err := svc.Update(ctx, created.ID, ProviderInput{Name: "Renamed CF"})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name != "Renamed CF" || updated.Credentials["apiToken"] != "cf-secret-token-123" {
		t.Fatalf("expected credentials preserved on update, got %+v", updated)
	}

	// RBAC check
	authSvc := auth.NewService(auth.NewSQLiteRepository(database.DB))
	_, _, _ = authSvc.SetupAdminWithMeta(ctx, "Admin", "admin@local.dev", "adminpass123", "127.0.0.1", "test")
	mw := auth.NewMiddleware(authSvc)
	h := NewHandler(svc, mw)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/credentials/dns-providers", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", w.Code)
	}

	summaries, err := svc.ListSummaries(ctx)
	if err != nil || len(summaries) != 1 || summaries[0].Name != "Renamed CF" {
		t.Fatalf("unexpected summaries: %+v err=%v", summaries, err)
	}

	if err := svc.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}

func TestCloudflareAndWebhookAdapters(t *testing.T) {
	ctx := context.Background()

	// Mock Cloudflare API
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z1","name":"example.com"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			_, _ = w.Write([]byte(`{"success":true,"result":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"rec-cf-1"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/zones/z1/dns_records/rec-cf-1":
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cfSrv.Close()

	cf, err := NewAdapter("cloudflare", map[string]string{"apiToken": "tok"}, map[string]string{"apiBaseUrl": cfSrv.URL}, cfSrv.Client())
	if err != nil {
		t.Fatalf("NewAdapter(cloudflare): %v", err)
	}
	if err := cf.Validate(ctx); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	zones, err := cf.ListZones(ctx)
	if err != nil || len(zones) != 1 || zones[0].ID != "z1" {
		t.Fatalf("ListZones: %+v %v", zones, err)
	}
	recID, err := cf.UpsertRecord(ctx, zones[0], Record{Type: "A", Name: "app.example.com", Content: "203.0.113.10", Proxied: true})
	if err != nil || recID != "rec-cf-1" {
		t.Fatalf("UpsertRecord: id=%q err=%v", recID, err)
	}
	if err := cf.DeleteRecord(ctx, zones[0], recID); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}

	// Mock Custom Webhook Adapter (checks HMAC signature header)
	var sawSig bool
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("X-GoPod-Signature-256"), "sha256=") {
			sawSig = true
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["action"] {
		case "validate":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "list_zones":
			_, _ = w.Write([]byte(`{"zones":[{"id":"zwh","name":"custom.dev"}]}`))
		case "upsert":
			_, _ = w.Write([]byte(`{"recordId":"rec-wh-1"}`))
		case "delete":
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer whSrv.Close()

	wh, err := NewAdapter("webhook", map[string]string{"signingSecret": "whsec"}, map[string]string{"url": whSrv.URL}, whSrv.Client())
	if err != nil {
		t.Fatalf("NewAdapter(webhook): %v", err)
	}
	if err := wh.Validate(ctx); err != nil {
		t.Fatalf("webhook Validate: %v", err)
	}
	whZones, err := wh.ListZones(ctx)
	if err != nil || len(whZones) != 1 || whZones[0].Name != "custom.dev" {
		t.Fatalf("webhook ListZones: %+v %v", whZones, err)
	}
	whRecID, err := wh.UpsertRecord(ctx, whZones[0], Record{Type: "A", Name: "api.custom.dev", Content: "198.51.100.5"})
	if err != nil || whRecID != "rec-wh-1" || !sawSig {
		t.Fatalf("webhook UpsertRecord: id=%q sawSig=%v err=%v", whRecID, sawSig, err)
	}
	if err := wh.DeleteRecord(ctx, whZones[0], whRecID); err != nil {
		t.Fatalf("webhook DeleteRecord: %v", err)
	}

	// Ensure Route53 builds valid SigV4 header & XML payload against mock
	var gotAuth string
	r53Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`<ListHostedZonesResponse><HostedZones><HostedZone><Id>/hostedzone/Z123</Id><Name>aws.example.</Name></HostedZone></HostedZones></ListHostedZonesResponse>`))
			return
		}
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		if !strings.Contains(buf.String(), "<Action>UPSERT</Action>") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`<ChangeResourceRecordSetsResponse/>`))
	}))
	defer r53Srv.Close()

	r53, err := NewAdapter("route53", map[string]string{"accessKeyId": "AKIA", "secretAccessKey": "SECRET"}, map[string]string{"apiBaseUrl": r53Srv.URL}, r53Srv.Client())
	if err != nil {
		t.Fatalf("NewAdapter(route53): %v", err)
	}
	r53Zones, err := r53.ListZones(ctx)
	if err != nil || len(r53Zones) != 1 || r53Zones[0].ID != "Z123" || !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 ") {
		t.Fatalf("route53 ListZones: zones=%+v auth=%q err=%v", r53Zones, gotAuth, err)
	}
	r53RecID, err := r53.UpsertRecord(ctx, r53Zones[0], Record{Type: "A", Name: "web.aws.example", Content: "192.0.2.1"})
	if err != nil || !strings.HasPrefix(r53RecID, "A:web.aws.example:") {
		t.Fatalf("route53 UpsertRecord: id=%q err=%v", r53RecID, err)
	}
}
