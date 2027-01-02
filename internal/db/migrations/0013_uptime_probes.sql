-- Phase 8: Lightweight domain uptime state and transition-only incident log.
CREATE TABLE IF NOT EXISTS domain_uptime_state (
    domain_id TEXT PRIMARY KEY,
    last_status TEXT NOT NULL DEFAULT 'unknown',
    last_http_code INTEGER NOT NULL DEFAULT 0,
    last_latency_ms INTEGER NOT NULL DEFAULT 0,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_checked_at DATETIME,
    last_transition_at DATETIME
);

CREATE TABLE IF NOT EXISTS domain_uptime_incidents (
    id TEXT PRIMARY KEY,
    domain_id TEXT NOT NULL,
    hostname TEXT NOT NULL,
    status TEXT NOT NULL,
    http_code INTEGER NOT NULL DEFAULT 0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    started_at DATETIME NOT NULL,
    resolved_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_domain_uptime_incidents_domain ON domain_uptime_incidents(domain_id, started_at DESC);
