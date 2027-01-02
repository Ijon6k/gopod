-- Phase 5: Vendor-agnostic DNS providers and domain record sync metadata.
CREATE TABLE IF NOT EXISTS dns_providers (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	provider_type TEXT NOT NULL,
	credentials_encrypted TEXT DEFAULT '',
	config_json TEXT DEFAULT '{}',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

ALTER TABLE domains ADD COLUMN dns_provider_id TEXT DEFAULT '';
ALTER TABLE domains ADD COLUMN dns_record_id TEXT DEFAULT '';
ALTER TABLE domains ADD COLUMN dns_proxied INTEGER DEFAULT 0;
