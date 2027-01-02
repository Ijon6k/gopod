package activity

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
	"github.com/ijon6k/gopod/internal/requestmeta"
)

func TestDeriveSubsystemAndFilteredEngineEvents(t *testing.T) {
	cases := map[string]string{
		"mcp.services_list":    "mcp",
		"service.deploy_start": "deploy",
		"ingress.reconcile":    "ingress",
		"domain.create":        "ingress",
		"notification.create":  "notifications",
		"template.import":      "templates",
		"backup.restore":       "backup",
		"gc.run":               "gc",
		"api_token.revoke":     "auth",
		"container.exec":       "runtime",
		"system.startup":       "system",
	}
	for action, want := range cases {
		if got := DeriveSubsystem(action); got != want {
			t.Fatalf("DeriveSubsystem(%q) = %q, want %q", action, got, want)
		}
	}

	database, err := db.Open(filepath.Join(t.TempDir(), "activity.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	Init(database.DB)
	t.Cleanup(func() { Init(nil) })

	ctx := requestmeta.With(context.Background(), requestmeta.Meta{
		Email:     "ops@example.com",
		Source:    "web",
		RequestID: "req-trace-1234",
	})
	EmitEngineEvent(ctx, "info", "system", "", "", "", "notification.create", "Channel Ops Bot added", map[string]any{"provider": "telegram"})
	EmitEngineEvent(context.Background(), "warn", "service", "svc-1", "proj-1", "engine", "ingress.reconcile", "Reconciled 4 domains", nil)

	store := NewStore(database.DB)
	bySub, total, err := store.ListEngineEventsFiltered(context.Background(), EngineEventFilter{Subsystem: "notifications", Limit: 10})
	if err != nil || total != 1 || len(bySub) != 1 {
		t.Fatalf("subsystem filter got total=%d len=%d err=%v", total, len(bySub), err)
	}
	if bySub[0].RequestID != "req-trace-1234" || bySub[0].Actor != "ops@example.com" {
		t.Fatalf("unexpected enriched event: %+v", bySub[0])
	}

	byReq, total, err := store.ListEngineEventsFiltered(context.Background(), EngineEventFilter{RequestID: "req-trace-1234", Limit: 10})
	if err != nil || total != 1 || len(byReq) != 1 || byReq[0].Action != "notification.create" {
		t.Fatalf("requestId filter got total=%d items=%+v err=%v", total, byReq, err)
	}

	byQuery, total, err := store.ListEngineEventsFiltered(context.Background(), EngineEventFilter{Query: "Reconciled", Limit: 10})
	if err != nil || total != 1 || len(byQuery) != 1 || byQuery[0].Subsystem != "ingress" {
		t.Fatalf("query filter got total=%d items=%+v err=%v", total, byQuery, err)
	}
}
