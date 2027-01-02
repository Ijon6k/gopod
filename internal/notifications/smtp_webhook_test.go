package notifications

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/pkg/crypto"
)

func TestWebhookHMACAndSMTPValidation(t *testing.T) {
	tmp := t.TempDir()
	if err := crypto.InitMasterKey(tmp); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(tmp, "notif_smtp.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	var gotSig string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-GoPod-Signature-256")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc := NewService(database.DB)
	svc.allowTestHTTP = true
	svc.allowTestLoopback = true

	var smtpSent bool
	var smtpSubject string
	svc.smtpSender = func(_ context.Context, cfg ChannelConfig, event, title, message string, fields map[string]string) error {
		smtpSent = true
		smtpSubject = sanitizeHeaderValue(title)
		return nil
	}

	ctx := context.Background()

	// Generic webhook with HMAC signing secret
	wh, err := svc.CreateChannel(ctx, UpsertChannelRequest{
		Name:          "Ops Webhook",
		Provider:      "webhook",
		WebhookURL:    srv.URL + "/hooks/gopod",
		SigningSecret: "my-super-secret",
		Events:        []string{EventUptimeDown, EventUptimeRecovered},
	})
	if err != nil {
		t.Fatalf("CreateChannel webhook: %v", err)
	}
	if !wh.HasSigningSecret {
		t.Fatalf("expected HasSigningSecret=true")
	}
	if err := svc.TestChannel(ctx, wh.ID); err != nil {
		t.Fatalf("TestChannel webhook: %v", err)
	}
	mac := hmac.New(sha256.New, []byte("my-super-secret"))
	mac.Write(gotBody)
	expectedSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != expectedSig {
		t.Fatalf("signature mismatch: got %q want %q", gotSig, expectedSig)
	}

	// SMTP channel creation & secret redaction
	smtpCh, err := svc.CreateChannel(ctx, UpsertChannelRequest{
		Name:     "Ops Email",
		Provider: "smtp",
		SMTPHost: "smtp.example.com",
		SMTPPort: 587,
		SMTPUser: "alerts@example.com",
		SMTPPass: "super-smtp-pass",
		SMTPFrom: "gopod@example.com",
		SMTPTo:   "ops@example.com, admin@example.com",
		SMTPTLS:  "starttls",
		Events:   []string{EventUptimeDown},
	})
	if err != nil {
		t.Fatalf("CreateChannel smtp: %v", err)
	}
	if !smtpCh.HasSecret || smtpCh.SMTPHost != "smtp.example.com" {
		t.Fatalf("unexpected smtp channel: %+v", smtpCh)
	}
	if err := svc.TestChannel(ctx, smtpCh.ID); err != nil {
		t.Fatalf("TestChannel smtp: %v", err)
	}
	if !smtpSent || !strings.Contains(smtpSubject, "GOPOD Notification Test") {
		t.Fatalf("expected smtpSender called, sent=%v subject=%q", smtpSent, smtpSubject)
	}

	// CRLF sanitization
	if got := sanitizeHeaderValue("Alert\r\nBcc: evil@example.com"); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("header injection not stripped: %q", got)
	}

	// SSRF check rejects private SMTP hosts
	if err := validateSMTPConfig(ChannelConfig{
		SMTPHost: "169.254.169.254",
		SMTPPort: 25,
		SMTPFrom: "a@example.com",
		SMTPTo:   "b@example.com",
	}, false); err == nil {
		t.Fatalf("expected SSRF SMTP host to be rejected")
	}
}
