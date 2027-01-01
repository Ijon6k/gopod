package audit

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestAuditLogCreateAndList(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open sqlite: %v", err)
	}
	defer db.Close()

	schema := `
	CREATE TABLE audit_events (
		id TEXT PRIMARY KEY,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		action TEXT NOT NULL,
		category TEXT NOT NULL DEFAULT 'runtime',
		outcome TEXT NOT NULL DEFAULT 'success',
		actor TEXT NOT NULL DEFAULT '',
		actor_user_id TEXT DEFAULT '',
		actor_email TEXT DEFAULT '',
		actor_name TEXT DEFAULT '',
		actor_role TEXT DEFAULT '',
		actor_type TEXT DEFAULT 'user',
		auth_method TEXT DEFAULT '',
		source TEXT DEFAULT 'web',
		token_id TEXT DEFAULT '',
		token_name TEXT DEFAULT '',
		token_prefix TEXT DEFAULT '',
		token_preset TEXT DEFAULT '',
		client_name TEXT DEFAULT '',
		client_version TEXT DEFAULT '',
		client_label TEXT DEFAULT '',
		ip TEXT DEFAULT '',
		user_agent TEXT DEFAULT '',
		request_id TEXT DEFAULT '',
		project_id TEXT DEFAULT '',
		service_id TEXT DEFAULT '',
		target_type TEXT DEFAULT '',
		target_id TEXT DEFAULT '',
		target_label TEXT DEFAULT '',
		summary TEXT DEFAULT '',
		detail_json TEXT DEFAULT '',
		error TEXT DEFAULT '',
		legacy INTEGER NOT NULL DEFAULT 0
	);
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("failed to run schema: %v", err)
	}

	repo := NewSQLiteRepository(db)
	svc := NewService(repo)

	ctx := context.Background()
	if err := svc.Record(ctx, "service.deploy", "admin", "aerochat-web", "deployment", "127.0.0.1", "success"); err != nil {
		t.Fatalf("failed to record audit log: %v", err)
	}

	if err := svc.Record(ctx, "user.login", "admin", "session", "security", "127.0.0.1", "success"); err != nil {
		t.Fatalf("failed to record second audit log: %v", err)
	}

	// Test list all
	logs, err := svc.List(ctx, "all", 10)
	if err != nil {
		t.Fatalf("failed to list audit logs: %v", err)
	}
	if len(logs) != 2 {
		t.Fatalf("expected 2 audit logs, got %d", len(logs))
	}

	// Test category filter
	deployLogs, err := svc.List(ctx, "deployment", 10)
	if err != nil {
		t.Fatalf("failed to list deployment audit logs: %v", err)
	}
	if len(deployLogs) != 1 {
		t.Fatalf("expected 1 deployment log, got %d", len(deployLogs))
	}
	if deployLogs[0].Target != "aerochat-web" {
		t.Errorf("expected target 'aerochat-web', got %q", deployLogs[0].Target)
	}
}
