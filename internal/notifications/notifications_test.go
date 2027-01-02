package notifications

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func TestNotificationsCRUDAndDelivery(t *testing.T) {
	tmp := t.TempDir()
	if err := crypto.InitMasterKey(tmp); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(tmp, "notif.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	var discordGot, telegramGot string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.HasPrefix(r.URL.Path, "/discord") {
			discordGot = string(body)
		} else if strings.Contains(r.URL.Path, "/sendMessage") {
			telegramGot = string(body)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc := NewService(database.DB)
	svc.allowTestHTTP = true
	svc.allowTestLoopback = true
	svc.telegramAPIBase = srv.URL

	ctx := context.Background()

	// SSRF protection verifies blocked hosts even if scheme matches
	for _, blocked := range []string{
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.1/hook",
		"https://172.16.0.1/hook",
		"https://192.168.1.1/hook",
		"https://127.0.0.1/hook",
		"https://gopod.internal/hook",
	} {
		if _, err := validateWebhookURL(blocked, false, false); err == nil {
			t.Fatalf("expected SSRF webhook URL %q to be rejected", blocked)
		}
	}

	dCh, err := svc.CreateChannel(ctx, UpsertChannelRequest{
		Name:       "Homelab Discord",
		Provider:   "discord",
		WebhookURL: srv.URL + "/discord/secret-token-123",
		Events:     []string{EventDeployFailed},
	})
	if err != nil {
		t.Fatalf("CreateChannel discord failed: %v", err)
	}
	if strings.Contains(dCh.WebhookHint, "secret-token-123") {
		t.Fatalf("redaction leaked secret webhook token: %+v", dCh)
	}

	tCh, err := svc.CreateChannel(ctx, UpsertChannelRequest{
		Name:     "Ops Telegram",
		Provider: "telegram",
		BotToken: "12345:SECRETTOKEN",
		ChatID:   "-100123456",
		Events:   []string{EventBackupFailed},
	})
	if err != nil {
		t.Fatalf("CreateChannel telegram failed: %v", err)
	}

	if err := svc.TestChannel(ctx, dCh.ID); err != nil {
		t.Fatalf("TestChannel discord failed: %v", err)
	}
	if err := svc.TestChannel(ctx, tCh.ID); err != nil {
		t.Fatalf("TestChannel telegram failed: %v", err)
	}

	if !strings.Contains(discordGot, "GOPOD Notification Test") {
		t.Fatalf("expected discord payload, got: %s", discordGot)
	}
	var tgMap map[string]any
	if err := json.Unmarshal([]byte(telegramGot), &tgMap); err != nil || tgMap["chat_id"] != "-100123456" {
		t.Fatalf("unexpected telegram payload: %s (%v)", telegramGot, err)
	}
	if tgMap["parse_mode"] != "HTML" {
		t.Fatalf("expected HTML parse_mode, got %v", tgMap["parse_mode"])
	}

	// Verify underscores, brackets, and HTML metacharacters are safely escaped for Telegram
	telegramGot = ""
	if err := svc.sendProvider(ctx, "telegram", ChannelConfig{
		BotToken: "12345:SECRETTOKEN",
		ChatID:   "-100123456",
	}, EventDeployFailed, "Deploy failed: my_service_1", "Error <boom> with *unmatched [markdown", map[string]string{
		"volume_name": "pg_data_vol",
	}); err != nil {
		t.Fatalf("sendProvider telegram HTML failed: %v", err)
	}
	if err := json.Unmarshal([]byte(telegramGot), &tgMap); err != nil {
		t.Fatalf("unmarshal telegram alert failed: %v", err)
	}
	textStr, _ := tgMap["text"].(string)
	if !strings.Contains(textStr, "&lt;boom&gt;") || !strings.Contains(textStr, "my_service_1") || !strings.Contains(textStr, "<code>pg_data_vol</code>") {
		t.Fatalf("expected escaped HTML payload, got: %s", textStr)
	}

	list, err := svc.ListChannels(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListChannels got %d (%v), want 2", len(list), err)
	}
}

type fakeAuditRecorder struct {
	events []string
}

func (f *fakeAuditRecorder) Record(_ context.Context, action, _, target, _, _, status string) error {
	f.events = append(f.events, action+"|"+target+"|"+status)
	return nil
}

func TestNotificationsValidationSecretPreservationAndAudit(t *testing.T) {
	// Strict validation rejects non-Discord webhook hosts and malformed Telegram config.
	if _, err := validateWebhookURL("https://example.com/api/webhooks/123/abc", false, false); err == nil {
		t.Fatal("expected non-Discord webhook host to be rejected")
	}
	if _, err := validateWebhookURL("https://discord.com/other/path", false, false); err == nil {
		t.Fatal("expected invalid Discord webhook path to be rejected")
	}
	if _, err := validateWebhookURL("https://discord.com/api/webhooks/12345/abcdef", false, false); err != nil {
		t.Fatalf("expected valid Discord webhook URL to pass, got %v", err)
	}
	if err := validateTelegramConfig("bad-token", "-100123456", false); err == nil {
		t.Fatal("expected invalid telegram bot token to fail")
	}
	if err := validateTelegramConfig("123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ", "not-a-chat-id", false); err == nil {
		t.Fatal("expected invalid telegram chat id to fail")
	}
	if err := validateTelegramConfig("123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ", "-1001234567890", false); err != nil {
		t.Fatalf("expected valid telegram config to pass, got %v", err)
	}

	tmp := t.TempDir()
	if err := crypto.InitMasterKey(tmp); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(tmp, "notif-audit.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	rec := &fakeAuditRecorder{}
	svc := NewService(database.DB)
	svc.allowTestHTTP = true
	svc.allowTestLoopback = true
	svc.telegramAPIBase = srv.URL
	svc.SetAuditRecorder(rec)

	ctx := context.Background()
	ch, err := svc.CreateChannel(ctx, UpsertChannelRequest{
		Name:     "Ops Bot",
		Provider: "telegram",
		BotToken: "12345:SUPERSECRETTOKEN",
		ChatID:   "-100999888",
		Events:   []string{EventDeployFailed},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Editing label with blank BotToken must keep the stored encrypted token working.
	updated, err := svc.UpdateChannel(ctx, ch.ID, UpsertChannelRequest{
		Name:     "Ops Bot Renamed",
		BotToken: "",
		Events:   []string{EventDeployFailed, EventBackupFailed},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "Ops Bot Renamed" || !updated.HasSecret {
		t.Fatalf("expected renamed channel keeping secret, got %+v", updated)
	}
	if err := svc.TestChannel(ctx, ch.ID); err != nil {
		t.Fatalf("test channel after blank-secret edit failed: %v", err)
	}
	if err := svc.DeleteChannel(ctx, ch.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	joined := strings.Join(rec.events, "\n")
	if strings.Contains(joined, "SUPERSECRETTOKEN") {
		t.Fatalf("audit log leaked telegram secret: %s", joined)
	}
	for _, want := range []string{"notification.create|", "notification.update|", "notification.test|", "notification.delete|"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing audit event %q in:\n%s", want, joined)
		}
	}
}

func TestValidateWebhookURLHardening(t *testing.T) {
	for _, rawIP := range []string{
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
		"100.64.0.1",
		"100.100.100.200",
		"0.0.0.1",
		"192.0.0.1",
		"192.0.2.1",
		"198.18.0.1",
		"198.51.100.1",
		"203.0.113.1",
	} {
		ip := net.ParseIP(rawIP)
		if !isBlockedWebhookIP(ip) {
			t.Fatalf("expected IP %q to be blocked", rawIP)
		}
	}
	if isBlockedWebhookIP(net.ParseIP("162.159.135.232")) {
		t.Fatal("expected public IP 162.159.135.232 to be allowed")
	}

	for _, blocked := range []string{
		"https://[::ffff:127.0.0.1]/api/webhooks/1/2",
		"https://100.64.0.1/api/webhooks/1/2",
		"https://100.100.100.200/api/webhooks/1/2",
		"https://198.18.0.1/api/webhooks/1/2",
		"https://user:pass@discord.com/api/webhooks/123/abc",
		"https://discord.com/api/webhooks/../v10/users/@me",
		"https://discord.com/api/webhooks/%2e%2e/v10/users/@me",
		"https://discord.com/api/webhooks/",
	} {
		if _, err := validateWebhookURL(blocked, false, false); err == nil {
			t.Fatalf("expected webhook URL %q to be rejected", blocked)
		}
	}

	for _, allowed := range []string{
		"https://discord.com/api/webhooks/123456789/valid_token-123",
		"https://discordapp.com/api/webhooks/123456789/valid_token-123",
	} {
		if _, err := validateWebhookURL(allowed, false, false); err != nil {
			t.Fatalf("expected webhook URL %q to be accepted, got %v", allowed, err)
		}
	}
}

func TestNotificationScopingAndRetry(t *testing.T) {
	if !matchesScope("", "", map[string]string{"projectId": "p1"}) {
		t.Fatal("global channel should match all events")
	}
	if !matchesScope("proj-a", "", map[string]string{"projectId": "proj-a"}) {
		t.Fatal("project-scoped channel should match matching projectId")
	}
	if !matchesScope("proj-a", "", map[string]string{"Project": "PROJ-A"}) {
		t.Fatal("project-scoped channel should match case-insensitive Project field")
	}
	if matchesScope("proj-a", "", map[string]string{"projectId": "proj-b"}) {
		t.Fatal("project-scoped channel must not match other project")
	}
	if !matchesScope("proj-a", "svc-1", map[string]string{"projectId": "proj-a", "serviceId": "svc-1"}) {
		t.Fatal("service-scoped channel should match exact project and service")
	}
	if matchesScope("proj-a", "svc-1", map[string]string{"projectId": "proj-a", "serviceId": "svc-2"}) {
		t.Fatal("service-scoped channel must not match other service")
	}

	normalized := normalizeEvents([]string{EventServiceLifecycle, EventDomainChanged, EventSecurityAlert, EventBackupSucceeded, "unknown.event"})
	if len(normalized) != 4 {
		t.Fatalf("expected 4 valid events, got %v", normalized)
	}

	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("temporary error"))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc := &Service{httpClient: srv.Client()}
	if err := svc.postJSON(context.Background(), srv.URL, map[string]string{"ok": "1"}, ""); err != nil {
		t.Fatalf("expected retry to succeed on 2nd attempt, got %v", err)
	}
	if attempts != 2 {
		t.Fatalf("expected exactly 2 attempts, got %d", attempts)
	}
}
