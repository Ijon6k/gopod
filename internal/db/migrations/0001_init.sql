-- GOPOD initial baseline schema (v0.2.0)

CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS services (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	status TEXT DEFAULT 'stopped',
	source TEXT DEFAULT '',
	branch TEXT DEFAULT 'main',
	image TEXT DEFAULT '',
	port INTEGER DEFAULT 3000,
	cpu_limit REAL DEFAULT 0,
	memory_limit INTEGER DEFAULT 0,
	restart_policy TEXT DEFAULT 'always',
	description TEXT DEFAULT '',
	quadlet_config TEXT DEFAULT '',
	compose_yaml TEXT DEFAULT '',
	k8s_yaml TEXT DEFAULT '',
	runtime_target TEXT DEFAULT '',
	env_vars TEXT DEFAULT '[]',
	advanced TEXT DEFAULT '{}',
	webhook_token TEXT DEFAULT '',
	git_repo TEXT DEFAULT '',
	git_branch TEXT DEFAULT 'main',
	dockerfile_path TEXT DEFAULT 'Dockerfile',
	ssh_key_id TEXT DEFAULT '',
	in_pod BOOLEAN DEFAULT 0,
	host_port INTEGER DEFAULT 0,
	host_ip TEXT DEFAULT '',
	source_type TEXT DEFAULT 'git',
	build_type TEXT DEFAULT 'dockerfile',
	build_path TEXT DEFAULT '/',
	publish_dir TEXT DEFAULT 'dist',
	pod_id TEXT DEFAULT '',
	registry_id TEXT DEFAULT '',
	auto_deploy BOOLEAN DEFAULT 1,
	watch_paths TEXT DEFAULT '',
	command TEXT DEFAULT '',
	entrypoint TEXT DEFAULT '',
	git_credential_id TEXT DEFAULT '',
	build_args TEXT DEFAULT '[]',
	webhook_provider TEXT DEFAULT '',
	webhook_secret TEXT DEFAULT '',
	compose_path TEXT DEFAULT 'docker-compose.yml',
	restrict_privileged BOOLEAN DEFAULT 0,
	github_app_id TEXT DEFAULT '',
	github_owner TEXT DEFAULT '',
	github_repo TEXT DEFAULT '',
	install_cmd TEXT DEFAULT '',
	build_cmd TEXT DEFAULT '',
	start_cmd TEXT DEFAULT '',
	spa_output BOOLEAN DEFAULT 0,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS domains (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
	target_container TEXT DEFAULT '',
	hostname TEXT NOT NULL UNIQUE,
	container_port INTEGER NOT NULL DEFAULT 3000,
	tls BOOLEAN DEFAULT 1,
	https_redirect BOOLEAN DEFAULT 1,
	path_prefix TEXT DEFAULT '/',
	strip_path_prefix BOOLEAN DEFAULT 0,
	websocket BOOLEAN DEFAULT 0,
	cors BOOLEAN DEFAULT 0,
	hsts BOOLEAN DEFAULT 1,
	basic_auth BOOLEAN DEFAULT 0,
	basic_auth_user TEXT DEFAULT '',
	basic_auth_pass TEXT DEFAULT '',
	dns_status TEXT DEFAULT 'pending',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS volume_snapshots (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	service_id TEXT DEFAULT '',
	volume_name TEXT NOT NULL,
	filename TEXT NOT NULL,
	size TEXT DEFAULT '',
	size_bytes INTEGER DEFAULT 0,
	status TEXT DEFAULT 'completed',
	compression TEXT DEFAULT 'gzip',
	remote_provider TEXT DEFAULT '',
	remote_destination_id TEXT DEFAULT '',
	remote_key TEXT DEFAULT '',
	checksum TEXT DEFAULT '',
	remote_status TEXT DEFAULT '',
	remote_error TEXT DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS volume_schedules (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	service_id TEXT DEFAULT '',
	volume_name TEXT NOT NULL,
	cron TEXT NOT NULL,
	label TEXT DEFAULT '',
	retention_count INTEGER DEFAULT 7,
	enabled BOOLEAN DEFAULT 1,
	last_run DATETIME,
	destination_id TEXT DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS backup_destinations (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	endpoint TEXT NOT NULL,
	region TEXT DEFAULT 'us-east-1',
	access_key TEXT DEFAULT '',
	secret_enc TEXT DEFAULT '',
	bucket TEXT NOT NULL,
	prefix TEXT DEFAULT '',
	path_style INTEGER DEFAULT 1,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS deployments (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
	version TEXT DEFAULT 'v1',
	commit_hash TEXT DEFAULT '',
	commit_message TEXT DEFAULT '',
	status TEXT DEFAULT 'running',
	duration TEXT DEFAULT '0s',
	trigger TEXT DEFAULT 'manual',
	number INTEGER DEFAULT 1,
	image TEXT DEFAULT '',
	config_snapshot TEXT DEFAULT '',
	started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	finished_at DATETIME
);

CREATE TABLE IF NOT EXISTS ssh_keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	public_key TEXT NOT NULL,
	private_key TEXT DEFAULT '',
	fingerprint TEXT DEFAULT '',
	type TEXT DEFAULT 'ed25519',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS container_registries (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	url TEXT NOT NULL,
	username TEXT NOT NULL,
	token TEXT DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS git_tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	provider TEXT NOT NULL,
	username TEXT DEFAULT '',
	token TEXT DEFAULT '',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS secrets (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	value TEXT DEFAULT '',
	driver TEXT DEFAULT 'file',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	email TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	name TEXT DEFAULT '',
	role TEXT DEFAULT 'admin',
	permissions_json TEXT DEFAULT '{}',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sessions (
	token TEXT PRIMARY KEY,
	id TEXT DEFAULT '',
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	ip_address TEXT DEFAULT '',
	user_agent TEXT DEFAULT '',
	last_seen_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	expires_at DATETIME NOT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id TEXT PRIMARY KEY,
	action TEXT NOT NULL,
	actor TEXT NOT NULL,
	target TEXT NOT NULL,
	category TEXT NOT NULL,
	ip TEXT DEFAULT '',
	status TEXT DEFAULT 'success',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS engine_events (
	id TEXT PRIMARY KEY,
	ts DATETIME DEFAULT CURRENT_TIMESTAMP,
	level TEXT DEFAULT 'info',
	scope TEXT DEFAULT 'system',
	service_id TEXT DEFAULT '',
	project_id TEXT DEFAULT '',
	actor TEXT DEFAULT '',
	action TEXT DEFAULT '',
	message TEXT DEFAULT '',
	data TEXT DEFAULT ''
);

CREATE TABLE IF NOT EXISTS activity_log (
	id TEXT PRIMARY KEY,
	ts DATETIME DEFAULT CURRENT_TIMESTAMP,
	actor TEXT DEFAULT '',
	action TEXT NOT NULL,
	entity TEXT DEFAULT '',
	entity_id TEXT DEFAULT '',
	project_id TEXT DEFAULT '',
	service_id TEXT DEFAULT '',
	status TEXT DEFAULT 'success',
	detail TEXT DEFAULT '',
	ip TEXT DEFAULT ''
);

CREATE TABLE IF NOT EXISTS metric_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts DATETIME DEFAULT CURRENT_TIMESTAMP,
	scope TEXT NOT NULL,
	target_id TEXT NOT NULL,
	cpu_pct REAL DEFAULT 0,
	mem_used_bytes INTEGER DEFAULT 0,
	mem_limit_bytes INTEGER DEFAULT 0,
	storage_used_gb REAL DEFAULT 0,
	storage_total_gb REAL DEFAULT 0,
	net_rx_bps REAL DEFAULT 0,
	net_tx_bps REAL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS system_settings (
	key TEXT PRIMARY KEY,
	value TEXT DEFAULT '',
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS project_members (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	role TEXT DEFAULT 'member',
	service_ids_json TEXT DEFAULT '[]',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (project_id, user_id)
);

CREATE TABLE IF NOT EXISTS notification_channels (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	provider TEXT NOT NULL,
	config_enc TEXT DEFAULT '',
	events_json TEXT DEFAULT '[]',
	enabled BOOLEAN DEFAULT 1,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS github_apps (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	slug TEXT DEFAULT '',
	app_id INTEGER DEFAULT 0,
	client_id TEXT DEFAULT '',
	client_secret_enc TEXT DEFAULT '',
	webhook_secret_enc TEXT DEFAULT '',
	private_key_enc TEXT DEFAULT '',
	installation_id INTEGER DEFAULT 0,
	html_url TEXT DEFAULT '',
	owner_login TEXT DEFAULT '',
	owner_type TEXT DEFAULT 'User',
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS github_app_states (
	state TEXT PRIMARY KEY,
	expires_at DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_services_project ON services(project_id);
CREATE INDEX IF NOT EXISTS idx_services_webhook ON services(webhook_token);
CREATE INDEX IF NOT EXISTS idx_domains_project ON domains(project_id);
CREATE INDEX IF NOT EXISTS idx_domains_service ON domains(service_id);
CREATE INDEX IF NOT EXISTS idx_deployments_service ON deployments(service_id);
CREATE INDEX IF NOT EXISTS idx_deployments_project ON deployments(project_id);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);
CREATE INDEX IF NOT EXISTS idx_sessions_id ON sessions(id);
CREATE INDEX IF NOT EXISTS idx_audit_category ON audit_logs(category);
CREATE INDEX IF NOT EXISTS idx_engine_events_service ON engine_events(service_id);
CREATE INDEX IF NOT EXISTS idx_engine_events_project ON engine_events(project_id);
CREATE INDEX IF NOT EXISTS idx_engine_events_level ON engine_events(level);
CREATE INDEX IF NOT EXISTS idx_engine_events_ts ON engine_events(ts);
CREATE INDEX IF NOT EXISTS idx_activity_project ON activity_log(project_id);
CREATE INDEX IF NOT EXISTS idx_activity_service ON activity_log(service_id);
CREATE INDEX IF NOT EXISTS idx_activity_action ON activity_log(action);
CREATE INDEX IF NOT EXISTS idx_activity_ts ON activity_log(ts);
CREATE INDEX IF NOT EXISTS idx_metric_samples_lookup ON metric_samples(scope, target_id, ts);
CREATE INDEX IF NOT EXISTS idx_project_members_user ON project_members(user_id);

INSERT OR IGNORE INTO projects (id, name, description)
VALUES ('system', 'GoPod System', 'Internal system placeholder for platform disaster recovery snapshots');
