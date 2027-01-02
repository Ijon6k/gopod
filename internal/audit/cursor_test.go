package audit

import (
	"context"
	"database/sql"
	"testing"

	"github.com/ijon6k/gopod/internal/requestmeta"

	_ "modernc.org/sqlite"
)

const cursorTestSchema = `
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

func newCursorTestService(t *testing.T) *Service {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(cursorTestSchema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	return NewService(NewSQLiteRepository(db))
}

func TestCursorKeysetAndScope(t *testing.T) {
	svc := newCursorTestService(t)
	ctx := context.Background()
	rows := []Event{
		{Action: "service.deploy", ProjectID: "p1", ServiceID: "s1", Outcome: "success"},
		{Action: "service.deploy", ProjectID: "p1", ServiceID: "s2", Outcome: "failed"},
		{Action: "ingress.create", ProjectID: "p2", ServiceID: "s3", Outcome: "success"},
		{Action: "user.login", Category: "security", Outcome: "success"},
	}
	for _, ev := range rows {
		if err := svc.RecordEvent(ctx, ev); err != nil {
			t.Fatalf("RecordEvent: %v", err)
		}
	}

	first, cursor, more, err := svc.ListCursor(ctx, CursorFilter{Limit: 2})
	if err != nil {
		t.Fatalf("Cursor first: %v", err)
	}
	if len(first) != 2 || !more || cursor == "" {
		t.Fatalf("expected 2 rows with cursor and more, got %d cursor=%q more=%v", len(first), cursor, more)
	}
	second, next, more, err := svc.ListCursor(ctx, CursorFilter{Limit: 2, Cursor: cursor})
	if err != nil {
		t.Fatalf("Cursor second: %v", err)
	}
	if len(second) != 2 || more || next != "" {
		t.Fatalf("expected final 2 rows, got %d next=%q more=%v", len(second), next, more)
	}
	seen := map[string]bool{}
	for _, l := range append(first, second...) {
		if seen[l.ID] {
			t.Fatalf("duplicate row across cursor pages: %s", l.ID)
		}
		seen[l.ID] = true
	}

	scoped, _, _, err := svc.ListCursor(ctx, CursorFilter{
		Limit:           20,
		Scoped:          true,
		ScopedProjects:  []string{"p1"},
		AllowedServices: []string{"s1"},
	})
	if err != nil {
		t.Fatalf("Cursor scoped: %v", err)
	}
	if len(scoped) != 1 || scoped[0].ServiceID != "s1" {
		t.Fatalf("scope filter leaked or dropped rows: %+v", scoped)
	}
}

func TestRecordEventEnrichesRequestMeta(t *testing.T) {
	svc := newCursorTestService(t)
	ctx := requestmeta.With(context.Background(), requestmeta.Meta{
		UserID: "u1", Email: "alex@example.com", Name: "Alex", Role: "admin",
		ActorType: "token", AuthMethod: "api_token", Source: "mcp",
		TokenID: "t1", TokenName: "laptop", TokenPrefix: "gp_abcd", TokenPreset: "operator",
		ClientName: "Claude Code", ClientVersion: "1.2.3", ClientLabel: "Claude Code 1.2.3",
		IP: "10.0.0.5", UserAgent: "node", RequestID: "req-1",
	})
	if err := svc.RecordEvent(ctx, Event{
		Action: "service.deploy", Actor: "ignored", IP: "127.0.0.1",
		TargetLabel: "web", ProjectID: "p1", ServiceID: "s1",
	}); err != nil {
		t.Fatalf("RecordEvent: %v", err)
	}
	items, _, _, err := svc.ListCursor(context.Background(), CursorFilter{Limit: 10})
	if err != nil {
		t.Fatalf("Cursor: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 event, got %d", len(items))
	}
	got := items[0]
	if got.ActorEmail != "alex@example.com" || got.ActorName != "Alex" || got.Source != "mcp" ||
		got.TokenName != "laptop" || got.ClientName != "Claude Code" || got.ClientVersion != "1.2.3" ||
		got.IP != "10.0.0.5" || got.RequestID != "req-1" {
		t.Fatalf("meta not enriched: %+v", got)
	}
}

func TestCursorSearchQuery(t *testing.T) {
	svc := newCursorTestService(t)
	ctx := context.Background()
	events := []Event{
		{Action: "service.deploy", Actor: "alice", TargetID: "svc-alpha", TargetLabel: "Alpha API", Summary: "deployed alpha", ProjectID: "p1", ServiceID: "svc-alpha"},
		{Action: "ingress.update", Actor: "bob", TargetID: "dom-beta", TargetLabel: "beta.example.com", Summary: "updated tls", ProjectID: "p2", ServiceID: "svc-beta"},
	}
	for _, ev := range events {
		if err := svc.RecordEvent(ctx, ev); err != nil {
			t.Fatalf("RecordEvent: %v", err)
		}
	}
	cases := []struct {
		query string
		want  string
	}{
		{"svc-alpha", "svc-alpha"},
		{"beta.example.com", "dom-beta"},
		{"deployed alpha", "svc-alpha"},
		{"ingress.update", "dom-beta"},
		{"bob", "dom-beta"},
	}
	for _, tc := range cases {
		items, _, _, err := svc.ListCursor(ctx, CursorFilter{Limit: 10, Query: tc.query})
		if err != nil {
			t.Fatalf("ListCursor(query=%q): %v", tc.query, err)
		}
		if len(items) != 1 || items[0].TargetID != tc.want {
			t.Fatalf("ListCursor(query=%q) got %+v, want target_id=%q", tc.query, items, tc.want)
		}
	}
}
