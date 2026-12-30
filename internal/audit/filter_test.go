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
	CREATE TABLE audit_logs (
		id TEXT PRIMARY KEY,
		action TEXT NOT NULL,
		actor TEXT NOT NULL,
		target TEXT NOT NULL,
		category TEXT NOT NULL,
		ip TEXT DEFAULT '',
		status TEXT DEFAULT 'success',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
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
