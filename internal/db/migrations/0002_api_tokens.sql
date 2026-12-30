-- Scoped API tokens for CLI, automation, and MCP clients.

CREATE TABLE IF NOT EXISTS api_tokens (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	prefix TEXT NOT NULL,
	preset TEXT NOT NULL DEFAULT 'observer',
	permissions_json TEXT NOT NULL DEFAULT '{}',
	project_scope TEXT DEFAULT '',
	expires_at DATETIME,
	last_used_at DATETIME,
	last_ip TEXT DEFAULT '',
	last_client TEXT DEFAULT '',
	last_tool TEXT DEFAULT '',
	call_count INTEGER NOT NULL DEFAULT 0,
	revoked_at DATETIME,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_api_tokens_user ON api_tokens(user_id);
CREATE INDEX IF NOT EXISTS idx_api_tokens_hash ON api_tokens(token_hash);
CREATE INDEX IF NOT EXISTS idx_api_tokens_revoked ON api_tokens(revoked_at);
