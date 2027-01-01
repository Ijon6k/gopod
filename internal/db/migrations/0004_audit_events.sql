-- Canonical structured audit trail. Replaces audit_logs + activity_log as the write target.

CREATE TABLE IF NOT EXISTS audit_events (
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

CREATE INDEX IF NOT EXISTS idx_audit_events_cursor ON audit_events(created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_project ON audit_events(project_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_service ON audit_events(service_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_source ON audit_events(source, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_actor ON audit_events(actor_user_id, created_at DESC, id DESC);

INSERT OR IGNORE INTO audit_events (
	id, created_at, action, category, outcome, actor, target_label, summary, target_type, target_id,
	ip, source, actor_type, auth_method, legacy
)
SELECT
	'legacy-aud-' || id, created_at, action, category, status, actor, target, target, 'legacy', target,
	ip, 'legacy', 'legacy', 'legacy', 1
FROM audit_logs;

INSERT OR IGNORE INTO audit_events (
	id, created_at, action, category, outcome, actor, target_type, target_id, target_label,
	summary, detail_json, project_id, service_id, ip, source, actor_type, auth_method, legacy
)
SELECT
	'legacy-act-' || id, ts, action, 'runtime', status, actor, entity, entity_id, entity,
	detail, detail, project_id, service_id, ip, 'legacy', 'legacy', 'legacy', 1
FROM activity_log;
