package cli

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
)

const minPasswordLength = 8

//nolint:gosec // CLI usage text, not a credential
const usageResetPassword = `Usage: gopod reset-password --email <email> [--db <path>] [--generate]

Resets a user's password directly against the local SQLite database for
host-side account recovery (no HTTP server or API token required).
All active sessions for the user are revoked immediately. Role, permissions,
and MFA settings are left unchanged.

Flags:
  --email <email>   Email address of the account to reset (required)
  --db <path>       Path to gopod.db (defaults to GOPOD_DB_PATH or standard paths)
  --generate        Generate a random temporary password and print it once

Examples:
  gopod reset-password --email admin@example.com
  gopod reset-password --email admin@example.com --generate
  podman exec -it gopod gopod reset-password --email admin@example.com
`

type resetPasswordOpts struct {
	Email      string
	DBPath     string
	Generate   bool
	PromptFunc func(prompt string) (string, error)
	Out        io.Writer
	ErrOut     io.Writer
}

func runResetPassword(e *env, args []string) error {
	var email, dbPath string
	var generate bool
	if _, err := subFlags("reset-password", args, func(fs *flag.FlagSet) {
		fs.StringVar(&email, "email", "", "Email address of the user to reset")
		fs.StringVar(&dbPath, "db", "", "Path to SQLite database file")
		fs.BoolVar(&generate, "generate", false, "Generate a random temporary password")
	}); err != nil {
		return err
	}
	return executeResetPassword(context.Background(), resetPasswordOpts{
		Email:      email,
		DBPath:     dbPath,
		Generate:   generate,
		PromptFunc: readHiddenPassword,
		Out:        e.out,
		ErrOut:     e.errOut,
	})
}

func readHiddenPassword(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("stdin is not a terminal; run interactively with a TTY or pass --generate")
	}
	fmt.Fprint(os.Stderr, prompt)
	raw, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	return string(raw), nil
}

func generateTempPassword() (string, error) {
	buf := make([]byte, 18) // 24 URL-safe base64 characters
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate temporary password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func executeResetPassword(ctx context.Context, opts resetPasswordOpts) error {
	email := strings.ToLower(strings.TrimSpace(opts.Email))
	if email == "" {
		return errors.New("--email is required")
	}

	out := opts.Out
	if out == nil {
		out = io.Discard
	}

	database, err := db.Open(strings.TrimSpace(opts.DBPath))
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = database.Close() }()

	authRepo := auth.NewSQLiteRepository(database.DB)
	user, err := authRepo.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("user %q not found", email)
		}
		return fmt.Errorf("look up user: %w", err)
	}
	if user == nil {
		return fmt.Errorf("user %q not found", email)
	}

	var newPassword string
	if opts.Generate {
		newPassword, err = generateTempPassword()
		if err != nil {
			return err
		}
	} else {
		prompt := opts.PromptFunc
		if prompt == nil {
			prompt = readHiddenPassword
		}
		first, err := prompt("New password: ")
		if err != nil {
			return err
		}
		if len(first) < minPasswordLength {
			return fmt.Errorf("password must be at least %d characters", minPasswordLength)
		}
		confirm, err := prompt("Confirm new password: ")
		if err != nil {
			return err
		}
		if first != confirm {
			return errors.New("passwords do not match")
		}
		newPassword = first
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	if err := authRepo.UpdatePassword(ctx, user.ID, string(hash)); err != nil {
		return fmt.Errorf("update password: %w", err)
	}

	revoked, err := authRepo.DeleteUserSessions(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("revoke active sessions: %w", err)
	}

	// Best-effort audit entry; password reset is already committed.
	auditSvc := audit.NewService(audit.NewSQLiteRepository(database.DB))
	_ = auditSvc.RecordEvent(ctx, audit.Event{
		Action:      "auth.password_reset",
		Actor:       "cli:reset-password",
		Source:      "cli",
		Category:    "security",
		Target:      user.Email,
		TargetType:  "user",
		TargetID:    user.ID,
		TargetLabel: user.Email,
		Outcome:     "success",
	})

	fmt.Fprintf(out, "Password updated for %s (revoked %d active session(s)).\n", user.Email, revoked)
	if opts.Generate {
		fmt.Fprintf(out, "Temporary password (shown once): %s\n", newPassword)
		fmt.Fprintln(out, "Change it immediately in Settings -> Security & Sessions after signing in.")
	}
	if user.TOTPEnabled {
		fmt.Fprintln(out, "Note: Two-factor authentication (MFA) remains enabled for this account.")
	}
	return nil
}
