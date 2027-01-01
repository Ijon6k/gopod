package audit

import (
	"context"
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestAuditListFilteredAndPagination(t *testing.T) {
	database, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer database.Close()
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
	);`
	if _, err := database.Exec(schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	svc := NewService(NewSQLiteRepository(database))
	ctx := context.Background()
	_ = svc.Record(ctx, "mcp.backups_manage", "token:opencode (a@b.c)", "snap-1", "storage", "10.0.0.1", "success")
	_ = svc.Record(ctx, "mcp.backups_manage", "token:opencode (a@b.c)", "snap-2", "storage", "10.0.0.1", "failure")
	_ = svc.Record(ctx, "service.deploy", "token:opencode (a@b.c)", "svc-1", "deployments", "10.0.0.1", "success")
	_ = svc.Record(ctx, "user.login", "other-user", "session", "security", "10.0.0.2", "success")

	got, total, err := svc.ListFiltered(ctx, ListFilter{Action: "mcp.backups_manage", Status: "failure"})
	if err != nil {
		t.Fatalf("ListFiltered: %v", err)
	}
	if total != 1 || len(got) != 1 || got[0].Target != "snap-2" {
		t.Fatalf("action+status filter mismatch: total=%d logs=%+v", total, got)
	}

	page1, total, err := svc.ListFiltered(ctx, ListFilter{Actor: "opencode", Limit: 1, Offset: 0})
	if err != nil {
		t.Fatalf("ListFiltered page1: %v", err)
	}
	if total != 3 || len(page1) != 1 {
		t.Fatalf("pagination mismatch: total=%d len=%d", total, len(page1))
	}
	page2, _, err := svc.ListFiltered(ctx, ListFilter{Actor: "opencode", Limit: 1, Offset: 1})
	if err != nil {
		t.Fatalf("ListFiltered page2: %v", err)
	}
	if len(page2) != 1 || page2[0].ID == page1[0].ID {
		t.Fatalf("expected distinct second page entry: p1=%+v p2=%+v", page1, page2)
	}

	catLogs, total, err := svc.ListFiltered(ctx, ListFilter{Category: "security"})
	if err != nil {
		t.Fatalf("ListFiltered category: %v", err)
	}
	if total != 1 || len(catLogs) != 1 || catLogs[0].Category != "security" {
		t.Fatalf("category filter mismatch: total=%d logs=%+v", total, catLogs)
	}
}
