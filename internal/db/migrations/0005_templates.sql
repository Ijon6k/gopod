CREATE TABLE IF NOT EXISTS templates (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT DEFAULT '',
	category TEXT NOT NULL DEFAULT 'Other',
	icon TEXT DEFAULT '',
	tags_json TEXT DEFAULT '[]',
	version TEXT DEFAULT '1.0.0',
	compose_yaml TEXT NOT NULL,
	env_json TEXT DEFAULT '[]',
	notes TEXT DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
