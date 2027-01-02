package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
)

func seedResetTestDB(t *testing.T) (string, *auth.User) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "gopod.db")
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	ctx := context.Background()
	repo := auth.NewSQLiteRepository(database.DB)
	hash, err := bcrypt.GenerateFromPassword([]byte("oldpassword123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	user := auth.User{
		ID:           "usr-admin-1",
		Email:        "admin@example.com",
		PasswordHash: string(hash),
		Name:         "Admin",
		Role:         "admin",
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	// Seed two active sessions that must both be revoked on reset.
	for _, tok := range []string{"gs_tok_1", "gs_tok_2"} {
		if err := repo.CreateSession(ctx, auth.Session{
			Token:     tok,
			UserID:    user.ID,
			ExpiresAt: time.Now().Add(24 * time.Hour),
		}); err != nil {
			t.Fatalf("create session: %v", err)
		}
	}
	return dbPath, &user
}

func TestResetPassword_ValidationAndErrors(t *testing.T) {
	dbPath, _ := seedResetTestDB(t)
	ctx := context.Background()

	// Missing email
	if err := executeResetPassword(ctx, resetPasswordOpts{DBPath: dbPath}); err == nil {
		t.Fatal("expected error for missing email")
	}

	// Unknown user
	err := executeResetPassword(ctx, resetPasswordOpts{
		Email:  "nobody@example.com",
		DBPath: dbPath,
		PromptFunc: func(string) (string, error) {
			return "newpassword123", nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected user not found error, got: %v", err)
	}

	// Too short password
	err = executeResetPassword(ctx, resetPasswordOpts{
		Email:  "admin@example.com",
		DBPath: dbPath,
		PromptFunc: func(string) (string, error) {
			return "short", nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "8 characters") {
		t.Fatalf("expected min length error, got: %v", err)
	}

	// Confirmation mismatch
	calls := 0
	err = executeResetPassword(ctx, resetPasswordOpts{
		Email:  "admin@example.com",
		DBPath: dbPath,
		PromptFunc: func(string) (string, error) {
			calls++
			if calls == 1 {
				return "newpassword123", nil
			}
			return "differentpass123", nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "do not match") {
		t.Fatalf("expected mismatch error, got: %v", err)
	}
}

func TestResetPassword_InteractiveUpdatesHashRevokesSessionsAndAudits(t *testing.T) {
	dbPath, user := seedResetTestDB(t)
	ctx := context.Background()
	var out bytes.Buffer

	err := executeResetPassword(ctx, resetPasswordOpts{
		Email:  "  ADMIN@Example.com  ",
		DBPath: dbPath,
		PromptFunc: func(string) (string, error) {
			return "brandnewpass99", nil
		},
		Out: &out,
	})
	if err != nil {
		t.Fatalf("executeResetPassword: %v", err)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer func() { _ = database.Close() }()

	repo := auth.NewSQLiteRepository(database.DB)
	updated, err := repo.GetUserByEmail(ctx, user.Email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("brandnewpass99")); err != nil {
		t.Fatalf("new password hash did not verify: %v", err)
	}
	if updated.Role != "admin" {
		t.Fatalf("expected role preserved as admin, got %q", updated.Role)
	}

	for _, tok := range []string{"gs_tok_1", "gs_tok_2"} {
		sess, _, err := repo.GetSession(ctx, tok)
		if err != nil {
			t.Fatalf("GetSession: %v", err)
		}
		if sess != nil {
			t.Fatalf("expected session %q to be revoked", tok)
		}
	}

	auditRepo := audit.NewSQLiteRepository(database.DB)
	logs, err := auditRepo.List(ctx, "", 10)
	if err != nil {
		t.Fatalf("audit list: %v", err)
	}
	if len(logs) == 0 {
		t.Fatal("expected audit log entry to be recorded")
	}
	if logs[0].Actor != "cli:reset-password" || logs[0].Category != "security" || logs[0].Status != "success" {
		t.Fatalf("unexpected audit entry: %+v", logs[0])
	}
	if !strings.Contains(out.String(), "revoked 2 active session(s)") {
		t.Fatalf("expected revocation count in output, got: %s", out.String())
	}
}

func TestResetPassword_GenerateMode(t *testing.T) {
	dbPath, user := seedResetTestDB(t)
	ctx := context.Background()
	var out bytes.Buffer

	err := executeResetPassword(ctx, resetPasswordOpts{
		Email:    user.Email,
		DBPath:   dbPath,
		Generate: true,
		Out:      &out,
	})
	if err != nil {
		t.Fatalf("executeResetPassword --generate: %v", err)
	}

	output := out.String()
	const marker = "Temporary password (shown once): "
	idx := strings.Index(output, marker)
	if idx < 0 {
		t.Fatalf("expected generated password in output, got: %s", output)
	}
	tempPW := strings.SplitN(output[idx+len(marker):], "\n", 2)[0]
	if len(tempPW) < 20 {
		t.Fatalf("expected generated password >= 20 chars, got %d (%q)", len(tempPW), tempPW)
	}
	if !strings.Contains(output, "Settings -> Security & Sessions") {
		t.Fatalf("expected reminder to change password in output, got: %s", output)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer func() { _ = database.Close() }()

	updated, err := auth.NewSQLiteRepository(database.DB).GetUserByEmail(ctx, user.Email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte(tempPW)); err != nil {
		t.Fatalf("generated password did not verify against stored hash: %v", err)
	}
}
