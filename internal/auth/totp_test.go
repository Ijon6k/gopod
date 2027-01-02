package auth

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/pkg/crypto"
)

type mockAuthNotifier struct {
	mu     sync.Mutex
	events []string
}

func (m *mockAuthNotifier) NotifyAsync(event, title, message string, fields map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, event)
}

func (m *mockAuthNotifier) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.events)
}

func TestTOTPRoundTripAndRecoveryCodes(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	uri := BuildTOTPURI("GoPod", "ops@example.com", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/") || !strings.Contains(uri, secret) {
		t.Fatalf("unexpected URI: %s", uri)
	}
	now := time.Now()
	code, err := GenerateTOTPCode(secret, now)
	if err != nil || len(code) != 6 {
		t.Fatalf("GenerateTOTPCode: %q %v", code, err)
	}
	if !VerifyTOTPCode(secret, code, now) {
		t.Fatalf("expected current code to verify")
	}
	if !VerifyTOTPCode(secret, code, now.Add(25*time.Second)) {
		t.Fatalf("expected code within ±1 window to verify")
	}
	if VerifyTOTPCode(secret, "000000", now) && code != "000000" {
		t.Fatalf("invalid code should fail")
	}

	codes, hashes, err := GenerateRecoveryCodes()
	if err != nil || len(codes) != 8 {
		t.Fatalf("GenerateRecoveryCodes: %v (%d)", err, len(codes))
	}
	ok, nextHashes := VerifyAndConsumeRecoveryCode(hashes, codes[0])
	if !ok {
		t.Fatalf("expected first recovery code to verify")
	}
	okAgain, _ := VerifyAndConsumeRecoveryCode(nextHashes, codes[0])
	if okAgain {
		t.Fatalf("recovery code must be single-use")
	}
}

func TestMFAFlowAndNewIPLoginAlert(t *testing.T) {
	tmp := t.TempDir()
	if err := crypto.InitMasterKey(tmp); err != nil {
		t.Fatalf("InitMasterKey: %v", err)
	}
	database, err := db.Open(filepath.Join(tmp, "mfa.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()

	svc := NewService(NewSQLiteRepository(database.DB))
	notifier := &mockAuthNotifier{}
	svc.SetNotifier(notifier)
	ctx := context.Background()

	user, _, err := svc.SetupAdminWithMeta(ctx, "Admin", "admin@example.com", "password123", "203.0.113.10", "Browser/1")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}

	// Setup + enable MFA
	setup, err := svc.SetupMFA(ctx, user.ID)
	if err != nil {
		t.Fatalf("SetupMFA: %v", err)
	}
	code, _ := GenerateTOTPCode(setup.Secret, time.Now())
	recovery, err := svc.VerifyAndEnableMFA(ctx, user.ID, code, "203.0.113.10")
	if err != nil || len(recovery) != 8 {
		t.Fatalf("VerifyAndEnableMFA: %v (%d)", err, len(recovery))
	}

	// Login from new IP triggers MFA challenge first
	_, sessTok, mfaTok, err := svc.LoginStepWithMeta(ctx, "admin@example.com", "password123", "198.51.100.42", "Browser/2")
	if err != nil || sessTok != "" || mfaTok == "" {
		t.Fatalf("expected MFA challenge, got sess=%q mfa=%q err=%v", sessTok, mfaTok, err)
	}

	// Verify MFA using recovery code -> issues session + fires new-IP security.alert
	gotUser, fullTok, usedRec, err := svc.VerifyMFALogin(ctx, mfaTok, recovery[0])
	if err != nil || gotUser == nil || fullTok == "" || !usedRec {
		t.Fatalf("VerifyMFALogin failed: err=%v usedRec=%v", err, usedRec)
	}
	if notifier.count() != 1 {
		t.Fatalf("expected 1 new-IP security.alert notification, got %d", notifier.count())
	}

	// Replaying consumed mfaToken fails
	if _, _, _, err := svc.VerifyMFALogin(ctx, mfaTok, code); err == nil {
		t.Fatalf("expected consumed mfaToken to be rejected")
	}

	// Admin disable resets MFA cleanly
	if err := svc.AdminDisableMFA(ctx, "admin@example.com", user.ID, "203.0.113.10"); err != nil {
		t.Fatalf("AdminDisableMFA: %v", err)
	}
	enabled, err := svc.GetMFAStatus(ctx, user.ID)
	if err != nil || enabled {
		t.Fatalf("expected MFA disabled after admin reset, got enabled=%v err=%v", enabled, err)
	}
}
