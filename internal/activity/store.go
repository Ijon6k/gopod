package activity

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/ijon6k/gopod/internal/requestmeta"
)

// EngineEventsCap bounds the engine_events table (ring buffer).
const EngineEventsCap = 20000

// Ring-buffer amortization: the cap DELETE scans the whole table, so running
// it on every insert turns each emit into an O(cap) SQLite write and holds
// the single-writer lock against unrelated endpoints. Both prunes therefore
// run one round every N inserts; the table may temporarily overshoot its cap
// by N-1 rows, which is fine for a diagnostic ring buffer.
const (
	engineEventPruneEvery = 250
	ActivityLogCap        = 50000
	activityLogPruneEvery = 500
)

// Per-package dashboards of how many inserts each table has seen. Touched
// exclusively via atomic ops, so it is safe across concurrent emitters.
var (
	engineEventSeq atomic.Uint64
)

var (
	mu        sync.RWMutex
	defaultDB *sql.DB
)

// Init registers the shared database handle used by the best-effort
// package-level helpers. Safe to call once at startup; nil disables emits.
func Init(db *sql.DB) {
	mu.Lock()
	defer mu.Unlock()
	defaultDB = db
}

func sharedDB() *sql.DB {
	mu.RLock()
	defer mu.RUnlock()
	return defaultDB
}

// DeriveSubsystem maps an operational action string to a canonical console subsystem.
func DeriveSubsystem(action string) string {
	a := strings.ToLower(strings.TrimSpace(action))
	switch {
	case strings.HasPrefix(a, "mcp."):
		return "mcp"
	case strings.HasPrefix(a, "deploy.") || strings.HasPrefix(a, "service.deploy") || strings.HasPrefix(a, "quadlet."):
		return "deploy"
	case strings.HasPrefix(a, "ingress.") || strings.HasPrefix(a, "domain.") || strings.HasPrefix(a, "caddy."):
		return "ingress"
	case strings.HasPrefix(a, "backup.") || strings.HasPrefix(a, "storage.") || strings.HasPrefix(a, "volume.snapshot"):
		return "backup"
	case strings.HasPrefix(a, "notification."):
		return "notifications"
	case strings.HasPrefix(a, "template."):
		return "templates"
	case strings.HasPrefix(a, "gc."):
		return "gc"
	case strings.HasPrefix(a, "auth.") || strings.HasPrefix(a, "api_token.") || strings.HasPrefix(a, "user.") || strings.HasPrefix(a, "session."):
		return "auth"
	case strings.HasPrefix(a, "runtime.") || strings.HasPrefix(a, "container.") || strings.HasPrefix(a, "pod.") || strings.HasPrefix(a, "image.") || strings.HasPrefix(a, "volume.") || strings.HasPrefix(a, "network.") || strings.HasPrefix(a, "service."):
		return "runtime"
	default:
		return "system"
	}
}

// EmitEngineEvent inserts a best-effort engine event and enforces the ring
// buffer cap with a single delete statement. Never returns an error to the
// caller and never panics.
func EmitEngineEvent(ctx context.Context, level, scope, serviceID, projectID, actor, action, message string, data any) {
	defer func() { _ = recover() }()
	db := sharedDB()
	if db == nil {
		return
	}
	meta := requestmeta.From(ctx)
	level = strings.ToLower(strings.TrimSpace(level))
	switch level {
	case "debug", "info", "warn", "error":
	default:
		level = "info"
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	switch scope {
	case "service", "project", "system":
	default:
		scope = "system"
	}
	subsystem := DeriveSubsystem(action)
	reqID := strings.TrimSpace(meta.RequestID)
	if strings.TrimSpace(actor) == "" {
		switch {
		case meta.Email != "":
			actor = meta.Email
		case meta.Name != "":
			actor = meta.Name
		case meta.TokenName != "":
			actor = "token:" + meta.TokenName
		default:
			actor = "system"
		}
	}

	dataStr := ""
	if data != nil {
		switch v := data.(type) {
		case string:
			dataStr = v
		case []byte:
			dataStr = string(v)
		default:
			if b, err := json.Marshal(v); err == nil {
				dataStr = string(b)
			}
		}
		if len(dataStr) > 8000 {
			dataStr = dataStr[:8000]
		}
	}
	if len(message) > 4000 {
		message = message[:4000]
	}

	// Full-uuid identifier: an 8-hex prefix collides at ~4.5% odds per 20k
	// rows (birthday bound) and a failed PK insert silently loses the event.
	id := "evt-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	now := time.Now().UTC()
	if ctx == nil {
		ctx = context.Background()
	}
	qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, _ = db.ExecContext(qctx,
		`INSERT INTO engine_events (id, ts, level, scope, subsystem, request_id, service_id, project_id, actor, action, message, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, now, level, scope, subsystem, reqID, serviceID, projectID, actor, action, message, dataStr,
	)
	// Ring-buffer cap, amortized: with equal-second timestamps the ordering by
	// rowid is the honest insertion order. Best-effort by design.
	if engineEventSeq.Add(1)%engineEventPruneEvery == 0 {
		_, _ = db.ExecContext(qctx,
			`DELETE FROM engine_events WHERE rowid NOT IN (SELECT rowid FROM engine_events ORDER BY rowid DESC LIMIT ?)`,
			EngineEventsCap,
		)
	}
}

// RecordActivity inserts a best-effort user-facing activity record.
// Never fails the caller; no-op when the store is not initialized.
func RecordActivity(ctx context.Context, actor, action, entity, entityID, projectID, serviceID, status, detail, ip string) {
	defer func() { _ = recover() }()
	db := sharedDB()
	if db == nil {
		return
	}
	if strings.TrimSpace(action) == "" {
		return
	}
	if status == "" {
		status = "success"
	}
	if len(detail) > 8000 {
		detail = detail[:8000]
	}
	meta := requestmeta.From(ctx)
	authMethod := meta.AuthMethod
	if authMethod == "" && meta.Source == "" {
		authMethod = "system"
	}
	source := meta.Source
	actorType := meta.ActorType
	if source == "" {
		source = "system"
		actorType = "system"
	}
	displayActor := meta.Email
	if displayActor == "" {
		displayActor = meta.Name
	}
	if displayActor == "" {
		displayActor = strings.TrimSpace(actor)
	}
	if displayActor == "" || displayActor == "operator" {
		displayActor = "system"
		if actorType == "" {
			actorType = "system"
		}
	}
	if actorType == "" {
		actorType = "user"
	}
	ipAddr := meta.IP
	if ipAddr == "" {
		ipAddr = ip
	}
	id := "aud-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	now := time.Now().UTC()
	if ctx == nil {
		ctx = context.Background()
	}
	qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, _ = db.ExecContext(qctx,
		`INSERT INTO audit_events (
			id, created_at, action, category, outcome, actor, actor_user_id, actor_email, actor_name,
			actor_role, actor_type, auth_method, source, token_id, token_name, token_prefix, token_preset,
			client_name, client_version, client_label, ip, user_agent, request_id, project_id, service_id,
			target_type, target_id, target_label, summary, detail_json, error, legacy
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', 0)`,
		id, now.UTC().Format(time.RFC3339Nano), action, "runtime", status, displayActor, meta.UserID, meta.Email, meta.Name,
		meta.Role, actorType, authMethod, source, meta.TokenID, meta.TokenName, meta.TokenPrefix, meta.TokenPreset,
		meta.ClientName, meta.ClientVersion, meta.ClientLabel, ipAddr, meta.UserAgent, meta.RequestID, projectID, serviceID,
		entity, entityID, entity, detail, detail,
	)
}
